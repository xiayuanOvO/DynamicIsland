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
- `internal/nowplaying/`：系统媒体会话与播放控制（含 Windows 网易云音乐日志同步）。macOS 优先使用正在播放的系统会话。系统会话为空或已暂停时，若 Spotify 正在播放，直接读取其曲目与进度，并将控制命令发给 Spotify。`media_darwin.go` 监听 Spotify 的播放状态通知，系统媒体流没有更新时也能识别播放变化。`music_darwin.js` 将 Spotify 的毫秒时长换算为秒。
- `internal/audiolevel/`：系统音频频谱采集
- `internal/audioout/`：系统音频输出设备枚举与切换。macOS 监听 Core Audio 的默认设备、音量和静音变化，切换设备时重新绑定。监听注册失败或其他平台沿用轮询。
- `internal/lyrics/`：歌词加载、缓存、在线多源搜索与逐字/QRC 解析
- `internal/battery/`：本机与蓝牙设备电量读取
- `internal/screenrec/`：录屏封装及 Windows 原生录屏组件调用
- `internal/windowsps/`：Windows PowerShell 调用封装
- `native/macos/`、`native/windows/`：各平台原生辅助工具源码
- `scripts/`：打包脚本（`build-macos.sh`、`build.ps1`）
- `rules/`：补充业务规则（如有）

## `internal/island/` 文件分组

- **入口与窗口**：`run.go`、`island.go`、`mode.go`、`view.go`、`stage_view.go`（展开面板与舞台切换）、`stage_media.go`（媒体舞台与唱片封面）、`stage_weather.go`（天气舞台与城市列表）、`display.go`、`dock*.go`、`fullscreen*.go`、`window_*.go`、`backdrop_windows.go`、`glass.go`、`notch.go`、`overlay.go`
- **动画与空闲态**：`animation*.go`、`idle.go`、`idle_face.go`、`idle_settings.go`、`rim_glow.go`、`capsule_alert.go`、`theme.go`、`icons.go`
- **媒体与歌词**：`media.go`、`media_artwork.go`、`media_spectrum.go`、`audio_output.go`、`lyrics.go`（歌词加载与悬浮窗状态）、`lyric_overlay_view.go`（悬浮歌词排版与过渡）、`lyric_word_render.go`（逐字渲染与收起态歌词）、`stage_lyrics.go`（展开媒体舞台的右栏歌词布局）、`player_lyric_scroll.go`（媒体舞台与全屏共用的歌词浏览、恢复跟随和跳转）、`lyric_manager.go`、`lyric_offset.go`
- **全屏播放**：`fullscreen_player.go` 管理窗口、频谱采集与帧率，`fullscreen_player_controls.go` 提供共享播放控件，进度条下方右侧的音量按钮可调节系统音量和静音，左侧的「…」菜单可切换音频输出、调整单曲歌词偏移、打开歌词管理，以及选择布局、逐字效果与背景效果。逐字效果由 `playerWordEffects` 注册，各布局共用 `playerWordEffect` 偏好。`fullscreen_player_word_effects.go` 按播放位置计算每行的高亮位置与长音强度，`shaders/words.kage` 对整行字形做连续变形与着色。「长音辉光」使用当前行的绘制回调跟随播放位置，高亮前后始终复用同一份字形贴图，长音另存光晕，由 `shaders/sustain_word.kage` 合成逐字高亮、缩放与辉光。换行缩放沿用 `shaders/sustain.kage`。默认保留各布局原有表现，缺少逐字时间或开启减少动态效果时回退到整句显示。`fullscreen_player_layouts.go` 中的 `playerLayouts` 注册布局及背景焦点，默认使用「分栏歌词」，按 `L` 循环切换，布局 ID 保存在 `settings.json` 的 `playerLayout`。`fullscreen_player_lyrics.go` 复用逐字歌词，处理滚动、边缘渐隐和跳转时的歌词偏移。「分栏歌词」和「纯歌词」支持在歌词区滚轮浏览，点击歌词跳转，停滚 4 秒后恢复跟随播放。`fullscreen_player_artwork.go` 仅在全屏时异步读取缓存原图，提取暗部、中间色与亮部，用于「封面氛围」和「暮色云雾」。「暮色云雾」在原图取色不可用时使用缩略图主色，两者均不可用时保留默认蓝紫色。新增效果时，在 `shaders/<id>.kage` 实现 `scene`，并在 `fullscreen_player_effects.go` 的 `playerEffects` 注册。效果 ID 写入 `settings.json` 的 `playerEffect`，应保持稳定。`fullscreen_player_focus.go` 实现「聚焦歌词」，根据播放时间控制换句虚化，使用 `shaders/focus.kage` 让相邻两行反向起伏。「黑胶轮播」在 `fullscreen_player_vinyl.go` 中按绘制时间累计封面转角，旋转帧率沿用律动帧率设置，无上限时跟随屏幕刷新，暂停时保留角度，歌词沿弧线切换。「水镜歌词」在 `fullscreen_player_mirror.go` 中用 `shaders/mirror.kage` 对歌词和译文一起生成水面倒影。`fullscreen_player_stages.go` 中的「星环律动」将平滑后的频谱左右镜像排列，用 StrokePolyline 绘制径向刻度，「三联银幕」将同一幅封面分成三个缓慢移动的取景窗，「歌词隧道」让唱过的歌词向上缩小淡出。`fullscreen_player_scenes.go` 中的「斜切海报」将句序、歌词和封面叠放。「诗词映像」在 `fullscreen_player_poem.go` 中按歌曲和非空歌词行序选择排版与转场。错落横排、侧译竖排、一字长卷和首字放大为一组，双列竖排、斜向渐大、衬字竖排和上下对句为另一组，交替使用并在组内打乱。一字长卷下方的金线跟随已唱文字延伸。聚焦、横向展开、聚拢、飘落、扇形展开、墨迹晕染、金砂聚散、朱红叠影和折页开合独立排序，跳转后保持同一句的排版与转场。出字由播放位置和歌词偏移驱动，优先使用逐字时间，多字中文词在词内分配时间，停顿期间不提前显示后续内容。只有行时间时按行时长估算分句或逐字进度，暂停和跳转保留对应进度，减少动态效果时显示整句。长句、非中文歌词和显式选择的逐字特效沿用横排。「余烬飞火」用 `shaders/embers.kage` 绘制烟雾，火星按窗口分辨率单独绘制。各布局共用 `playerEffect`，切换布局保留当前背景。旧配置上次停留在「聚焦歌词」时，优先沿用该布局中明确选择的背景。
- **功能组件**：`detail_header.go`、`weather_*.go`、`china_cities.go`、`battery.go`、`timer.go`、`todos.go`、`todo_view.go`、`clipboard*.go`
- **录屏**：`screen_record.go` 管理录制会话，`screen_record_prepare.go` 管理准备窗口与热键，`screen_record_selection.go` 处理选区与窗口吸附，`screen_record_hud.go` 提供工具条、状态条与录制边框，`screen_record_settings.go` 管理设置与音频源，`screen_record_preview.go` 展示录制结果。
- **设置与运维**：`settings.go`、`settings_view.go`、`stage_rail_settings.go`（导航栏位置、横向标签排序与展开面板预览）、`updates.go`、`app_log.go`、`performance*.go`、`preview.go`

## 本地持久化文件

应用目录在 macOS 为 `~/Library/Application Support/DynamicIsland/`，在 Windows 为 `%AppData%\DynamicIsland\`。

| 相对路径 | 用途 |
| --- | --- |
| `settings.json` | 应用与外观设置 |
| `data/clipboard.db` | 剪贴板历史及设置（SQLite） |
| `data/todos.json`、`data/lyric-offsets.json`、`data/alerts.json` | 待办与提醒、单曲歌词偏移、低电量与明日有雨提醒去重状态 |
| `data/updater.json`、`data/shelf.json` | 更新偏好与检查时间、旧版暂存数据（如有） |
| `logs/app.log`、`logs/performance.log` | 运行日志、性能采样与 MyGo 帧统计 |
| `cache/lyrics/` | 在线歌词缓存 |
| `cache/weather.json`、`cache/weather-cities.json` | 主城市天气缓存与按城市键保存的额外城市天气缓存 |
| `lyrics/` | 用户手动放置的本地 `.lrc` 文件 |

启动取得单实例锁后，`storage.go` 在打开日志和数据库之前将旧文件原地移入对应子目录。若目标已存在则保留两份，应用使用新路径。手动歌词、`update-keys/` 及未识别文件不移动。专辑封面仍在系统用户缓存目录的 `DynamicIsland/artwork/`（上限 64 MiB）。

## 待办提醒

`todos.go` 按提醒时间调度，列表仍按截止时间排序。默认提醒时间为 `due` 减去 `leadMinutes`。选择「稍后提醒」后，`notified` 标记本次原提醒已处理，`snoozeUntil` 单独保存下一次提醒的绝对时间。取消或成功送达后清除 `snoozeUntil`，改标题保留提醒，修改截止时间或提前量按新的时间计算。勾选完成会清除本次稍后提醒，重复事项仍按原截止时间推算下一次。

启动和系统唤醒时检查到期事项。保存待办后重排定时器，按最近的提醒时间唤醒，等待期间每分钟校对一次系统时钟。没有待发送的提醒时停止计时。系统通知在后台发送，结果回到主线程处理。编辑或推迟提醒写盘成功后才取消旧请求，迟到的回调不能覆盖新提醒。

`checkTodoReminders` 每次检查只为本次新触发的待办生成一个胶囊，按截止时间依次保存在 `todo` 与 `moreTodos`。系统通知仍逐项发送。点击系统通知时，`openTodoReminder` 只移除对应的胶囊条目。编辑、完成、删除或推迟提醒写盘成功后也会移除对应条目。首项移除后下一项递补，整组为空才清除胶囊。

点击胶囊时，`openTodoCapsule` 打开整批待办。多项提醒按 ID 和原截止时间临时分组，只影响详情列表的展示顺序。重复待办推进到下一次后离开分组，撤销后回到原位。`todo_view.go` 在列表展开后按待办 ID 滚动并聚焦一次，若有编辑中的草稿则等返回列表后再定位。

完成、删除或清空已完成后，`todoUndo` 在内存中保留受影响的条目和原位置 8 秒。下一次成功写入的用户操作会替换或清除撤销记录。通知送达只更新对应条目，撤销时保留其他条目的最新提醒状态。撤销通过 `commitTodoChange` 写盘，成功后取消已推进的重复提醒并重新调度，写入失败可重试。

## 天气

天气是导航栏中的一级舞台，收起态天气、明日有雨提醒和其他舞台的天气摘要都可直接打开。天气舞台高 296 px，导航栏在底部时随面板高度动画移动。左侧列表首项为设置窗指定的主城市，自动定位时显示「我的位置」。右侧显示所选城市的当前天气、逐小时与最多 14 天预报。城市搜索优先查询内置中国城市库，未命中时使用在线地名搜索。

`settings.json` 中的 `weatherCity` 继续控制收起态天气、摘要与明日有雨提醒。`weatherCities` 记录最多 10 个额外城市。进入天气舞台会并发更新缺失或超过一小时的额外城市缓存，同一城市复用正在进行的请求。新增城市后立即请求天气。请求失败时优先显示缓存，缺少缓存时提供重试。切换或删除所选额外城市只影响天气舞台中的预报。

## 性能调试

在「设置 → 调试模式」中打开「开启调试模式」，会自动显示可拖动的置顶监控窗，并可使用性能日志和提醒测试。关闭设置窗口后调试继续运行。关闭调试模式会同时关闭监控窗并停止记录性能日志，重启应用后默认关闭。

- 监控窗每秒采样一次，展示近 30 秒的窗口重绘频率、进程 CPU 和常驻内存趋势，以及 Go 堆、每秒分配量、协程数和每秒 GC 次数。Hz 按主窗绘制回调计数，进入全屏播放器后改计全屏绘制，包含动画局部重绘，排除监控窗自身。静止时可为 0 Hz。此值不代表显示器刷新率或 GPU 实际呈现帧率。
- 关闭监控窗或按 Esc 可单独停止实时监控，再次打开「显示性能监控悬浮窗」可恢复。实时监控跳过逐线程统计，默认不写日志。比较空闲占用时可单独打开「性能日志」，关掉监控窗和设置窗口，保持两轮的播放状态、律动帧率和显示内容一致。
- 点击「性能日志」一行的「打开日志目录」可在文件管理器中定位 `performance.log`，或在 macOS 使用 `tail -f "$HOME/Library/Application Support/DynamicIsland/logs/performance.log"`。

- 每 5 秒输出一组 `[性能]` 记录，停止时补齐最后一段。CPU 按单个逻辑核心为 100% 计算。macOS、Windows 记录主进程及界面线程的 CPU、其余线程中最忙的 3 个线程 ID 和 CPU。仅比较两个采样点均存在的线程，不含辅助进程。Go 协程可在不同线程间调度。
- RSS 是进程常驻内存。Go 堆为采样时的堆对象占用，分配量与 GC 次数为区间增量。界面构建次数可用于排查静止时的意外刷新。
- 构建、绘制、动画、操作和后台任务按名称汇总调用次数、总耗时、平均及最长耗时。计时包含等待，嵌套操作可能重叠。绘制项测量应用的自定义绘图回调，不包含 GPU 呈现。需要逐帧查看布局、绘制和提交耗时时，可在启动前设置 `MYGO_FRAME_STATS=8`，由 MyGo 记录超过 8 毫秒的帧。
- 做短时对照时可用 `MYGO_FRAME_STATS=all` 记录全部帧。按采样开始和结束时间统计 `mygo: frame … took`，其中 `painted again` 表示复用界面树的重绘。多个窗口共用同一份日志。逐帧日志会增加开销并加快滚动，两轮应使用相同设置，及时保存日志。
- 收起播放时，动态边框和频谱共用律动帧率，关闭动态边框后由频谱按需唤醒。进入全屏播放器或关闭「全屏时隐藏灵动岛」后暂停前台全屏检测。全屏歌词和控件可单独刷新，动态背景在两次 30 Hz 更新之间复用画面。「长音辉光」普通字请求 30 Hz 重绘，长音和余辉跟随显示器刷新，字间停顿只等待下一字。换行、跳转和控件动画仍可单独触发界面构建。
- 新增计时点使用 `defer measurePerformance().finish("分类/动作")`，只使用固定的功能名称或内部枚举。异步任务应在真正执行工作的地方计时，避免记录剪贴板内容、歌名和文件路径。
- 两份日志分别缓存、清理和滚动。点击「打开日志目录」会先写入该日志的待写记录，再选中对应文件。若文件尚未生成，则直接打开所在目录。各自满 32 行或首条等待 5 秒后批量写入。关闭性能开关时写完性能日志，正常退出时写完两份日志。每份日志在内存中保留最近 300 行，每个文件超过 128 KiB 时保留近期记录。异常终止可能丢失尚未写入的批次。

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
