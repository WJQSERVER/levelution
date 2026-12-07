package models

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

// HFFile is one file of a Hugging Face repository.
type HFFile struct {
	Path   string
	Size   int64
	SHA256 string // LFS sha256, "" when the file is not stored in LFS
}

// ParseHFURL splits a Hugging Face resolve URL
// (https://huggingface.co/<repo>/resolve/<revision>/<file>) into its
// endpoint, repository, revision and file.
func ParseHFURL(raw string) (endpoint, repo, revision, file string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "", "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 2; i < len(parts)-1; i++ {
		if parts[i] != "resolve" {
			continue
		}
		repo = strings.Join(parts[:i], "/")
		revision = parts[i+1]
		file = strings.Join(parts[i+2:], "/")
		if repo == "" || revision == "" || file == "" {
			return "", "", "", "", false
		}
		return u.Scheme + "://" + u.Host, repo, revision, file, true
	}
	return "", "", "", "", false
}

// ResolveURL is the URL of a file at a revision.
func ResolveURL(endpoint, repo, revision, file string) string {
	if endpoint == "" {
		endpoint = "https://huggingface.co"
	}
	return endpoint + "/" + repo + "/resolve/" + revision + "/" + file
}

type hfEntry struct {
	Type string `json:"type"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	LFS  *struct {
		OID  string `json:"oid"`
		Size int64  `json:"size"`
	} `json:"lfs"`
}

// ListRepoFiles lists the files of a repository at a revision, with the
// sha256 of the files Hugging Face stores in LFS.
func ListRepoFiles(ctx context.Context, endpoint, repo, revision string) ([]HFFile, error) {
	if endpoint == "" {
		endpoint = "https://huggingface.co"
	}
	u := endpoint + "/api/models/" + repo + "/tree/" + url.PathEscape(revision) + "?recursive=1"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("hugging face: %s: %s", repo, resp.Status)
	}
	var entries []hfEntry
	// A repository's file list is large but bounded; refuse to buffer a
	// runaway response.
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(&entries); err != nil {
		return nil, err
	}
	files := make([]HFFile, 0, len(entries))
	for _, e := range entries {
		if e.Type != "file" {
			continue
		}
		f := HFFile{Path: e.Path, Size: e.Size}
		if e.LFS != nil {
			f.SHA256 = e.LFS.OID
			if e.LFS.Size > 0 {
				f.Size = e.LFS.Size
			}
		}
		files = append(files, f)
	}
	return files, nil
}

// quantRe matches a quantization token as ggml names them: -q4_k_m, -q8_0,
// -f16, -bf16, -iq3_xxs.
var quantRe = regexp.MustCompile(`(?i)[-_.]((?:iq|q)\d+(?:_[a-z0-9]+)*|bf16|f16|f32)`)

// shardRe matches a split GGUF's part suffix, -00001-of-00003.
var shardRe = regexp.MustCompile(`(?i)[-_.]\d+-of-\d+$`)

// stripShard removes a split file's part suffix.
func stripShard(p string) string {
	ext := path.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	return shardRe.ReplaceAllString(stem, "") + ext
}

// QuantLevel extracts a file's quantization level as a display label
// ("Q4_K_M", "F16"), or "" when its name has none. The last quant token wins,
// so sharded and annotated names still resolve.
func QuantLevel(p string) string {
	stem := strings.TrimSuffix(stripShard(path.Base(p)), path.Ext(p))
	ms := quantRe.FindAllStringSubmatch(stem, -1)
	if len(ms) == 0 {
		return ""
	}
	return strings.ToUpper(ms[len(ms)-1][1])
}

// quantBase is the file name cut at its last quantization token, so files of
// the same model at different levels share it: model-q4_k-imatrix.gguf and
// model-q8_0.gguf both give model.gguf.
func QuantBase(p string) string {
	p = stripShard(p)
	dir, name := path.Split(p)
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	if loc := quantRe.FindAllStringIndex(stem, -1); loc != nil {
		stem = stem[:loc[len(loc)-1][0]]
	}
	return dir + stem + ext
}

// quantSuffix is what follows the last quantization token: the annotations
// such as -imatrix, which name a different file at the same level.
func quantSuffix(p string) string {
	stem := strings.TrimSuffix(stripShard(path.Base(p)), path.Ext(p))
	loc := quantRe.FindAllStringIndex(stem, -1)
	if loc == nil {
		return ""
	}
	return stem[loc[len(loc)-1][1]:]
}

// QuantChoice is one downloadable quantization of a model file: a single
// file, or every shard of a split model.
type QuantChoice struct {
	Label string
	Files []HFFile
	Size  int64
}

// QuantChoices picks the files that are the same model as registryFile at
// other quantization levels, heaviest (best quality) first. registryFile
// itself is always included, even when it has no quantization suffix.
func QuantChoices(files []HFFile, registryFile string) []QuantChoice {
	base := QuantBase(registryFile)
	byLabel := map[string]*QuantChoice{}
	var order []string
	for _, f := range files {
		if QuantBase(f.Path) != base {
			continue
		}
		label := QuantLevel(f.Path)
		if label == "" {
			label = "default"
		}
		if strings.Contains(strings.ToLower(quantSuffix(f.Path)), "imatrix") {
			label += " (imatrix)"
		}
		c, ok := byLabel[label]
		if !ok {
			c = &QuantChoice{Label: label}
			byLabel[label] = c
			order = append(order, label)
		}
		c.Files = append(c.Files, f)
		c.Size += f.Size
	}
	out := make([]QuantChoice, 0, len(order))
	for _, label := range order {
		c := byLabel[label]
		sort.Slice(c.Files, func(i, j int) bool { return c.Files[i].Path < c.Files[j].Path })
		out = append(out, *c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Size > out[j].Size })
	return out
}

// RepoQuantChoices groups a repository's GGUF files by model and returns the
// quantizations of the model with the most files (the largest on a tie), for
// repositories the registry does not point at.
func RepoQuantChoices(files []HFFile) []QuantChoice {
	groups := map[string][]HFFile{}
	for _, f := range files {
		if !strings.HasSuffix(strings.ToLower(f.Path), ".gguf") {
			continue
		}
		b := QuantBase(f.Path)
		groups[b] = append(groups[b], f)
	}
	var best string
	var bestN int
	var bestSize int64
	for b, fs := range groups {
		var size int64
		for _, f := range fs {
			size += f.Size
		}
		if len(fs) > bestN || (len(fs) == bestN && (size > bestSize || (size == bestSize && b < best))) {
			best, bestN, bestSize = b, len(fs), size
		}
	}
	if best == "" {
		return nil
	}
	return QuantChoices(files, groups[best][0].Path)
}
