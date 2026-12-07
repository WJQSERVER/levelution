# Levelution

CrispASR 的桌面 GUI：用 [MyGo](https://mygo.run) 原生 UI 绘制界面，用
[purego](https://github.com/ebitengine/purego) 直接调用 CrispASR 的 C ABI，
全程不启用 cgo。主要面向 Qwen3-ASR 及其 Qwen3 强制对齐器。

## 功能

- 选择音频或视频文件（视频经 ffmpeg 抽取音频，可截取片段），解码并重采样到 16 kHz 单声道
- 加载 GGUF 模型，运行转写，显示分段与词级时间戳
- 使用 `qwen3-forced-aligner` 做词级/字级强制对齐
- 导出 SRT / VTT / JSON / TXT
- 模型目录浏览、注册表模型下载（含进度）
- 弱剪辑页：多片段列表、时间线（视频轨 + 音频波形轨、可拖动播放头、缩放）、拼接导出
- 硬字幕烧录（libass），带进度与取消
- 界面文案走 MyGo 的 i18n 目录，当前只有简体中文

## 布局

```
main.go              MyGo 窗口入口
app/                 应用状态（signals）、各个页面和后台任务
audio/               音频解码（WAV/MP3/FLAC/OGG）与重采样
crispasr/            purego 绑定：动态库加载、session、结果、对齐、模型注册表
models/              模型下载器（原子写入、断点续传、进度）
locales/             ARB 语言目录（zh-Hans 为源语言）与生成的访问器
resources/           应用图标等资源
ref/                 参考源码（CrispASR 克隆），已被 git 忽略
```

## 依赖

- Go 1.27+
- MyGo 1.0 beta（由 `go.mod` 固定版本）
- `libcrispasr` 共享库（Vulkan 后端），由 CI 构建：

  `.github/workflows/build-libcrispasr.yml` 会 checkout 固定版本的
  CrispASR，在 Linux 和 Windows 上以 `BUILD_SHARED_LIBS=ON`、
  `GGML_VULKAN=ON` 构建 `crispasr-lib`，并打包成
  `libcrispasr-<os>-x86_64-vulkan` 产物。

## 运行

把 CI 产物里的共享库放到可执行文件同目录（或 `lib/`、`resources/` 下），
也可以设置环境变量：

```bash
export CRISPASR_LIB=/path/to/libcrispasr.so
```

Linux 下如果依赖库不在系统路径里，记得同时设置：

```bash
export LD_LIBRARY_PATH=/path/to/libcrispasr/lib:$LD_LIBRARY_PATH
```

然后：

```bash
go tool mygo dev     # 开发模式，热重载
go tool mygo build   # 打包
```

模型（Qwen3-ASR GGUF 与 `qwen3-forced-aligner`）不会打进安装包，在应用的
「模型」页下载到缓存目录，或在设置里指定自己的模型目录。

## 开发

```bash
go test ./...        # 包含无需窗口的 view 测试
go vet ./...
```

`crispasr/stub_test.go` 会在 Linux 上用 C 编译器（优先 `clang-23`）构建一个
小型的 `libcrispasr` 桩库，端到端验证 purego 的字符串、切片、整数、浮点返回
和结构体指针传参；没有 C 编译器时自动跳过。

## 发布

发布分成两条独立的轨道：

- **CrispASR 共享库**（`.github/workflows/build-libcrispasr.yml`，手动触发）：构建 Linux/Windows 四种工具链的 Vulkan 库，统一转成 `.tar.zst`，连同原始 `LICENSE` 发布为 `CrispASR-Lib-vX.Y.Z`。Levelution 不会重复构建它。
- **Levelution 应用**（`.github/workflows/release.yml`，`v*` tag 或手动触发）：从 `CrispASR-Lib-vX.Y.Z` 下载对应库，在 Linux/Windows 上执行 `go tool mygo build`，把应用产物发布到 `vX.Y.Z`。
  - Linux：`.tar.gz`、`.deb`、`.rpm`
  - Windows：NSIS 安装包 `levelution-setup-<version>-amd64.exe` 与便携 zip

`release.yml` 顶部的 `CRISPASR_LIB_RELEASE` 指向使用的库版本。应用版本号来自 `mygo.json`，发布时 tag 应与之一致。

配置与预设默认在用户配置目录；便携安装（可执行文件旁放 `portable` 标记或 `config/` 目录）会把它们留在应用文件夹内，也可以用 `LEVELUTION_CONFIG_DIR` 指定。

## i18n

`locales/zh-Hans.json` 是源语言目录。新增语言时放入同目录的
`en.json` 等文件，再运行：

```bash
go tool mygo generate
```

代码中统一通过 `locales.Xxx()` 访问文案。
