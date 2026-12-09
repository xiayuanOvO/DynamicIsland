# 架构与开发索引

面向开发者与 AI 协作的简明代码导航。完整产品功能说明见 [README.md](../README.md)。

## 技术栈与框架约定

- **语言与版本**：Go 1.27.3+（见 `go.mod`）
- **UI 框架**：`github.com/egoist/mygo`（`v0.11.1`，构建配置见 `mygo.json`）
  - 查阅 API 优先使用 `go doc github.com/egoist/mygo/...` 或参考现有文件，避免凭印象编写
  - 状态更新后通过对应窗口调用 `Invalidate()` 触发重绘；后台 goroutine 不应直接并发修改 UI 状态
- **本地存储**：SQLite（`modernc.org/sqlite`）与 JSON 文件
- **跨平台实现**：使用 Go 文件后缀（`*_darwin.go`、`*_windows.go`、`*_other.go`）区分平台逻辑

## 包结构

- `main.go`：程序入口，启动 `internal/island`
- `internal/island/`：主界面、窗口与布局、状态机、设置、主题、动画及各业务卡片
- `internal/nowplaying/`：系统媒体会话与播放控制（含 Windows 网易云音乐日志同步）
- `internal/audiolevel/`：系统音频频谱采集
- `internal/audioout/`：系统音频输出设备枚举与切换
- `internal/lyrics/`：歌词加载、缓存、在线多源搜索与逐字/QRC 解析
- `internal/battery/`：本机与蓝牙设备电量读取
- `internal/screenrec/`：录屏封装及 Windows 原生录屏组件调用
- `internal/windowsps/`：Windows PowerShell 调用封装
- `native/macos/`、`native/windows/`：各平台原生辅助工具源码
- `scripts/`：打包脚本（`build-macos.sh`、`build.ps1`）
- `rules/`：补充业务规则（如有）

## `internal/island/` 文件分组

- **入口与窗口**：`run.go`、`island.go`、`mode.go`、`view.go`、`stage_view.go`、`display.go`、`dock*.go`、`fullscreen*.go`、`window_*.go`、`backdrop_windows.go`、`glass.go`、`notch.go`、`overlay.go`
- **动画与空闲态**：`animation*.go`、`idle.go`、`idle_face.go`、`idle_settings.go`、`rim_glow.go`、`capsule_alert.go`、`theme.go`、`icons.go`
- **媒体与歌词**：`media.go`、`media_artwork.go`、`audio_output.go`、`lyrics.go`、`lyric_manager.go`、`lyric_offset.go`
- **全屏播放**：`fullscreen_player.go` 管理窗口、频谱采集与帧率，`fullscreen_player_controls.go` 提供共享播放控件，进度条下方左侧的「…」菜单可直接选择布局与背景效果。`fullscreen_player_layouts.go` 中的 `playerLayouts` 注册布局及背景焦点，默认使用「分栏歌词」，按 `L` 循环切换，布局 ID 保存在 `settings.json` 的 `playerLayout`。`fullscreen_player_lyrics.go` 复用逐字歌词，处理滚动、边缘渐隐和跳转时的歌词偏移。`fullscreen_player_artwork.go` 仅在全屏时异步读取缓存原图，提取暗部、中间色与亮部，用于默认的「封面氛围」效果。新增效果时，在 `shaders/<id>.kage` 实现 `scene`，并在 `fullscreen_player_effects.go` 的 `playerEffects` 注册。效果 ID 写入 `settings.json` 的 `playerEffect`，应保持稳定。`fullscreen_player_focus.go` 实现「聚焦歌词」，根据播放时间控制换句虚化，使用 `shaders/focus.kage` 让相邻两行反向起伏。该布局默认搭配「暮色云雾」，背景偏好单独保存到 `playerFocusEffect`。
- **功能组件**：`detail_header.go`、`weather_*.go`、`china_cities.go`、`battery.go`、`timer.go`、`todos.go`、`todo_view.go`、`clipboard*.go`、`screen_record*.go`、`widget_layout.go`
- **设置与运维**：`settings.go`、`settings_view.go`、`updates.go`、`app_log.go`、`preview.go`

## 本地持久化文件

| 路径 | 位置 | 用途 |
| --- | --- | --- |
| `settings.json` | 应用配置目录 | 应用与外观设置 |
| `todos.json` | 应用配置目录 | 待办事项与提醒记录 |
| `clipboard.db` | 应用配置目录 | 剪贴板历史（SQLite） |
| `lyrics/` | 应用配置目录 | 用户手动放置的本地 `.lrc` 文件 |
| `lyrics-cache/` | 应用配置目录 | 在线歌词缓存 |
| `DynamicIsland/artwork` | 系统用户缓存目录 | 专辑封面缓存（上限 64 MiB） |

## 常用检查命令

```sh
# 运行受影响包的单元测试（或全量）
go test ./internal/island

# 静态检查
go vet ./...

# 改动跨平台接口或平台特定文件时，补充 Windows 交叉静态检查
GOOS=windows GOARCH=amd64 go vet ./...
```

Windows 桌面集成测试（需在开启透明效果的 Windows x64 桌面会话运行）：

```powershell
go test -count=1 -tags desktoptest ./internal/island
```
