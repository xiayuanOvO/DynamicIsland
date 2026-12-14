# 灵动岛 · Dynamic Island

使用 Go + [MyGo](https://github.com/egoist/mygo) 原生 UI 实现的桌面灵动岛，支持 macOS 与 Windows，无需浏览器、Node.js 或 WebView2。

## 主要功能

- **空闲与交互**：默认停靠在屏幕顶部中央，空闲时收起为胶囊，显示表情、天气、设备电量与时间（支持自定义顺序与开关）。支持拖动定位、左右贴边停靠为小圆球、多显示器选择、全屏自动隐藏、开机自启，以及浅色 / 深色 / 跟随系统主题。
- **媒体播放与歌词**：
  - 实时显示当前播放曲目、封面（含黑胶样式与本地缓存）、进度条、播放控制、系统音频输出设备切换、音频频谱与边框律动效果；点击封面可切回播放器。
  - 支持桌面同步歌词与胶囊歌词，支持逐字高亮、双语翻译、字号/行数/过渡动画与单曲时间轴偏移（`±0.5s`）。
  - 在线歌词优先按 QQ 音乐、网易云音乐、酷狗音乐的顺序选用逐字歌词。没有逐字歌词时，按相同顺序选用普通歌词，最后尝试 LRCLIB。缺失的译文会从其他来源按原文和时间轴匹配补齐。支持右键「歌词管理」手动搜索与实时预览，也支持在配置目录 `lyrics/` 下放置本地 `.lrc` 文件。在线缓存自动离线复用，并在启动时清理超过一个月的旧缓存。
- **设备电量**：显示本机与已连接蓝牙设备（含蓝牙耳机左右耳与充电盒）电量；未充电蓝牙设备电量 ≤ 15% 时发送系统通知并在胶囊中提示。
- **天气与提醒**：展开可查看 24 小时及多日预报；支持自动定位与城市搜索、Open-Meteo / wttr.in 双源自动回退，以及次日有雨的胶囊提醒。
- **待办事项**支持新建、编辑和勾选完成，可设置截止时间、提前提醒及每天、工作日或每周重复。点击系统通知或胶囊提醒可定位到对应待办。
  - 多项待办同时提醒时，胶囊显示最早截止的一项和其余项数（如 `+2`）。点开胶囊，同批待办会集中显示在列表顶部的「本次提醒」中。重新从总览进入列表时恢复原排序。系统通知仍可逐条打开。
  - 勾选完成、删除或清空已完成后，8 秒内可在待办总览或列表顶栏点「撤销」，恢复原截止时间和稍后提醒。只保留最近一次操作，修改待办或退出应用后失效。
  - 点「稍后提醒」可选 5 分钟后、15 分钟后、1 小时后或截止时再提醒。点击提醒时间可改选或取消，原截止时间与重复规则保持不变。若提醒时间在应用退出期间到达，下次启动时会补发。
- **倒计时与番茄钟**：支持快捷预设与自定义时长、暂停/继续、加时与胶囊实时倒计时；到期通过系统通知与胶囊提醒。选择 25 分钟即开启番茄钟，专注结束后自动休息 5 分钟，两段结束时各有一次轻提示音。
  - 播放媒体时，胶囊右侧的小环显示倒计时进度。悬停或按 `Tab` 聚焦可查看剩余时间，点击或按 `Enter` 进入倒计时面板。隐藏倒计时标签或停靠在屏幕侧边时不显示小环。
- **剪贴板历史**：默认关闭，开启后本地 SQLite 记录纯文本与 PNG 图片（支持置顶、全文搜索、分页加载与快捷键呼出自动粘贴）。
- **屏幕录制**：支持全屏与框选区域录制（「范围」模式下移到窗口顶部可选整窗，移到窗口内部可选侧栏或内容区。单击确认，拖动自由框选，右键清除选区。只记忆上次录制模式，每次重新选区。选框阶段支持 `Enter` 开始、`Esc` 取消）、系统内录与麦克风，录完保存 MP4。右键预览可复制视频或转为 GIF 并复制，设置 → 录屏中可开启自动复制视频。转 GIF 需安装 FFmpeg 并加入 PATH，GIF 保存在原视频旁。
- **应用内更新**：正式安装版自动检查 GitHub Releases，支持签名校验与一键下载更新。

## 快捷键

| 快捷键（Windows） | 功能 |
| --- | --- |
| `Ctrl + Alt + Space` | 全局展开 / 收起（隐藏后重新显示，可在设置修改） |
| `Alt + Shift + V` | 全局打开剪贴板历史（需开启剪贴板记录，可在设置修改） |
| `Alt + Shift + R` | 开始 / 停止录屏（可在设置修改） |
| `Ctrl + Z` | 待办顶栏显示「撤销」时，撤销最近一次完成、删除或清空操作 |
| `Esc` | 收起面板、返回总览或退出录屏选框 |

> macOS 将 `Ctrl` 换为 `Command`，将 `Alt` 换为 `Option`。显示/隐藏、回到顶部、设置与退出可通过托盘/菜单栏操作；隐藏与设置也可通过右键菜单操作。

## 运行与构建

需要 **Go 1.27.3+**（`go.mod` 固定 MyGo v0.11.1）。

```sh
go mod download
go run .
```

- **开发热重载**：`go tool mygo dev`（macOS 首次开发前先运行 `./scripts/build-macos.sh --prepare-media` 以准备媒体适配器）。
- **macOS 打包**：需 Go、Xcode Command Line Tools 与 CMake，运行 `./scripts/build-macos.sh`，产物输出至 `dist/`。
- **Windows 打包**：需 Visual Studio Build Tools（含「使用 C++ 的桌面开发」与 Windows SDK），运行 `.\scripts\build.ps1`，产物（含 `DynamicIsland.exe` 与 `screen-recorder.exe`）输出至 `dist/`。

> macOS 识别窗口内部区域需要辅助功能权限，未授权时仍可选择整窗或手动框选。
>
> **系统权限说明**：macOS 首次使用音频频谱、系统通知、蓝牙电量或剪贴板自动粘贴时，需按系统提示授予相应权限（音频录制 / 通知 / 蓝牙 / 辅助功能）。

## 发布与自动更新

### 一次性配置

1. 运行 `go tool mygo keygen`，妥善保管 `mygo-update.key`（切勿提交到仓库）。
2. 在 GitHub 仓库的 **Settings → Secrets and variables → Actions** 配置：
   - Variable `UPDATE_PUBLIC_KEY`：`mygo-update.pub` 内容
   - Secret `MYGO_UPDATER_PRIVATE_KEY`：`mygo-update.key` 内容

### 发布版本

```sh
git tag v0.2.0
git push origin v0.2.0
```

推送标签后，GitHub Actions 会自动构建 macOS 与 Windows 安装包、更新清单并创建 Release 草稿，核对产物后发布为正式版即可。

## 开发与架构

- 模块索引、本地数据文件位置与开发检查命令见 [docs/architecture.md](docs/architecture.md)。
- 常用检查：

```sh
go test -race -count=1 -timeout=30m ./...
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
golangci-lint run ./...
```

## 数据来源

天气数据由 [Open-Meteo](https://open-meteo.com/) 与 [wttr.in](https://github.com/chubin/wttr.in) 提供 · 城市搜索由 [Open-Meteo Geocoding API](https://open-meteo.com/en/docs/geocoding-api) 提供 · 城市数据来自 [GeoNames](https://www.geonames.org/)（[CC BY 4.0](https://creativecommons.org/licenses/by/4.0/)）
