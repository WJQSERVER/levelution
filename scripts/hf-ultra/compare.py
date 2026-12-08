#!/usr/bin/env python3
"""Measures how far quantized GGUFs are from the F16 source.

Every tensor of a quantized file is dequantized in chunks beside the same
tensor of the source, and its cosine similarity, RMSE and largest absolute
difference are accumulated. The summary weighs each tensor by its elements.
"""
import argparse
from pathlib import Path

import numpy as np
from gguf import GGMLQuantizationType, GGUFReader, quants

CHUNK = 4 << 20  # dequantized elements per step


def values(tensor, start, count):
    """`count` dequantized values of a tensor, from element `start`."""
    qtype = tensor.tensor_type
    if qtype == GGMLQuantizationType.F32:
        return tensor.data.astype(np.float32, copy=False).ravel()[start:start + count]
    if qtype == GGMLQuantizationType.F16:
        return tensor.data.astype(np.float32).ravel()[start:start + count]
    block, size = quants.GGML_QUANT_SIZES[qtype]
    blocks = tensor.data.view(np.uint8).reshape(-1, size)
    first = start // block
    n = min((count + block - 1) // block, len(blocks) - first)
    if n <= 0:
        return np.empty(0, np.float32)
    return quants.dequantize(blocks[first:first + n], qtype).ravel()


def compare(src, dst):
    """Per-tensor statistics of dst against src, and their sum."""
    names = {t.name: t for t in src.tensors}
    rows = []
    total = dict(n=0, dot=0.0, a2=0.0, b2=0.0, sq=0.0, mx=0.0)
    for t in dst.tensors:
        u = names.get(t.name)
        if u is None or u.n_elements != t.n_elements:
            rows.append((t.name, None))
            continue
        st = dict(n=0, dot=0.0, a2=0.0, b2=0.0, sq=0.0, mx=0.0)
        for start in range(0, t.n_elements, CHUNK):
            x = values(u, start, CHUNK).astype(np.float64)
            y = values(t, start, CHUNK).astype(np.float64)
            n = min(len(x), len(y))
            x, y = x[:n], y[:n]
            d = x - y
            st["n"] += n
            st["dot"] += float(np.dot(x, y))
            st["a2"] += float(np.dot(x, x))
            st["b2"] += float(np.dot(y, y))
            st["sq"] += float(np.dot(d, d))
            if n:
                st["mx"] = max(st["mx"], float(np.max(np.abs(d))))
        rows.append((t.name, st))
        for k in total:
            total[k] += st[k]
    summary = dict(
        cos=total["dot"] / np.sqrt(total["a2"] * total["b2"]) if total["a2"] and total["b2"] else 0.0,
        rmse=np.sqrt(total["sq"] / total["n"]) if total["n"] else 0.0,
        max=total["mx"],
        n=total["n"],
    )
    return rows, summary


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", help="the F16 GGUF")
    parser.add_argument("quants", nargs="+", help="quantized GGUFs to compare")
    parser.add_argument("--top", type=int, default=8,
                        help="worst tensors to list for each file")
    args = parser.parse_args()

    src = GGUFReader(args.source)
    print("| File | Size | Cosine vs source | RMSE | Max abs diff |")
    print("| --- | --- | --- | --- | --- |")
    details = []
    for path in args.quants:
        rows, summary = compare(src, GGUFReader(path))
        size = Path(path).stat().st_size / 1e9
        print(f"| `{Path(path).name}` | {size:.2f} GB | {summary['cos']:.6f} | "
              f"{summary['rmse']:.6f} | {summary['max']:.4f} |")
        worst = sorted(
            (r for r in rows if r[1] is not None),
            key=lambda r: r[1]["sq"] / max(r[1]["n"], 1),
            reverse=True,
        )[:args.top]
        details.append((Path(path).name, worst))
    if details:
        print()
    for name, worst in details:
        print(f"Worst tensors of `{name}`:")
        for tensor, st in worst:
            print(f"- `{tensor}`: RMSE {(st['sq'] / max(st['n'], 1)) ** 0.5:.6f}, max {st['mx']:.4f}")
        print()


if __name__ == "__main__":
    main()
