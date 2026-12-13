<div align="center">

<img src="assets/logo.png" alt="DinoMusic Logo" width="96" height="96" />

# DinoMusic

**极简透明悬浮桌面 B 站音乐播放器 · 8 MB 单文件零依赖**

[![License: MIT](https://img.shields.io/badge/License-MIT-e8444e.svg?style=flat-square)](LICENSE)
[![Platform: Windows](https://img.shields.io/badge/Platform-Windows%2010%20%2F%2011-0078d4.svg?style=flat-square)](https://github.com/Hatari130/DinoMusic/releases)
[![Go](https://img.shields.io/badge/Built%20with-Go%20%2B%20WebView2-00ADD8.svg?style=flat-square)](https://go.dev/)
[![Size](https://img.shields.io/badge/Single%20EXE-~8.2%20MiB-2ea44f.svg?style=flat-square)](https://github.com/Hatari130/DinoMusic/releases)

*点击托盘里的小恐龙，把一台迷你播放器放到桌面上。鼠标移入时显示搜索、进度与歌单，移开后只留下设备本身。*

[下载 Windows 版](https://github.com/Hatari130/DinoMusic/releases/latest/download/DinoMusic.exe) · [10 秒动效预览](https://github.com/Hatari130/DinoMusic/releases/download/v1.1.0/DinoMusic-Preview.mp4) · [版本说明](https://github.com/Hatari130/DinoMusic/releases/latest) · [从源码构建](#-从源码构建)

<br />

<img src="assets/preview.png" alt="DinoMusic 的壁挂 CD 机、线性黑胶机、复古磁带、胡桃木音响，以及悬停控制区和同步歌词示例" width="100%" />

</div>

---

## ✨ 核心特性

- **🪶 极致轻量，双击即用**：纯 Go (`CGO_ENABLED=0`) + Win32 DWM + WebView2 构建，单文件 **`DinoMusic.exe` 约 8.2 MiB**，无需安装 `.NET` 或 `Node.js`。
- **🪟 真正全透明无黑底**：基于 Win32 `DwmExtendFrameIntoClientArea` 与 `WebView2` 透明合成，未悬停时无任何矩形黑底与按钮干扰，直接悬浮在桌面上。
- **🎚️ 4 套悬浮物理设备皮肤 + 纯粹歌词模式**（一键切换并自动记忆）：

| 模式 | 设计灵感与物理细节 |
| :--- | :--- |
| **CD 机** | 暖白壁挂机身搭配橙色拉绳，银色盘面保留虹彩反光。七段数字窗显示播放时间，红色读头随进度向外移动。 |
| **黑胶机** | 黑色唱纹衬托旋转的封面，线性双臂沿滑轨向内推进。琥珀色盘缘标记进度，暂停时唱头归位。 |
| **磁带** | 烟灰色外壳与复古条纹纸标。歌名印在标签上，左右带卷随播放进度改变厚度，卷得越满转得越慢。 |
| **音响** | 胡桃木箱体搭配金属面板。旋钮指示音量，VU 表针跟随音乐强弱摆动，振膜响应低频。 |
| **纯粹歌词** | 全屏透明上下渐隐自动滚动歌词（优先 B 站字幕 + 严格标题校验 LRC，宁缺毋滥不硬塞错词，点击任意一句跳转进度） |

四台设备都能显示当前曲目的封面，封面缺失或加载失败时使用内置的「落日海岸」插画。开启系统的减少动态效果设置后，旋转和表针动画会停用。若 WebView2 不支持音频流分析，音响仍会显示播放指示灯和音量，音乐照常播放。

- **🎵 完整 B 站音乐链路**：
  - 免登录自动维护 `buvid3/4` 与 WBI 签名，支持关键词防抖搜索、直接粘贴 `BV号` / 视频链接；
  - 自动解析 **多 P 视频** 与 **合集（`ugc_season`）**，像专辑一样选曲或整张入队；
  - 流式音频代理（128KB 缓冲 + `Range` 透传 + CDN 备用节点自动切换），支持任意拖拽进度并展示当前流**真实音频码率徽章**（如 `192K AAC`）。
- **🦖 贴心桌面细节**：
  - 可爱红色小恐龙双状态托盘图标（播放中右上角冒出暖金色小音符）；
  - Win11 原生暗色右键菜单、失焦自动收起 + 图钉固定 + `350ms` 防闪烁；
  - 全局快捷键 `Alt + S` 呼出搜索、物理多媒体键支持（`MediaSession`）、开机自启开关；
  - 音频流 `Cache-Control: no-store` 不落盘，WebView2 磁盘缓存硬限制 `10 MB`，长期听歌不占 C 盘空间。

---

## ⌨️ 快捷交互

| 操作 | 功能 |
| :--- | :--- |
| **左键单击托盘红恐龙** | 展开 / 收起悬浮播放器 |
| **右键单击托盘红恐龙** | 播放暂停 / 切歌 / 打开搜索 / 开机自启 / 退出 |
| **`Alt + S`**（全局） | 随时呼出窗口并自动聚焦搜索框 |
| **`Esc`** | 立即收起到托盘（后台持续播放） |
| **点击设备主体** | 切换播放 / 暂停 |
| **鼠标滚轮（控制栏区域）** | 细腻调节音量 |
| **点击顶部图钉图标** | 固定窗口悬浮在桌面，点击外部不自动收起 |

---

## 📦 快速使用

1. 前往 [Releases](https://github.com/Hatari130/DinoMusic/releases) 下载最新的 `DinoMusic.exe`；
2. 直接双击运行（Windows 11 / Windows 10 均自带系统级 WebView2 Runtime）；
3. 首次运行可在右下角任务栏 `^` 折叠区找到红色小恐龙，**拖出到任务栏右下角**即可永久外露。

> 本地歌单、队列与皮肤设置保存在 `%AppData%\DinoMusic\state.json`，纯 JSON 文本仅数 KB，不含音频文件。

---

## 🛠️ 从源码构建

本版本使用 **Go 1.27.4** 构建，工具链版本见 [go.mod](go.mod)。无需 GCC 或 Visual Studio。

```powershell
git clone https://github.com/Hatari130/DinoMusic.git
cd DinoMusic

# 打包单文件绿色版（约 8.2 MiB，已内置前端资源与恐龙图标）
$env:CGO_ENABLED = "0"
go build -trimpath -ldflags="-H windowsgui -s -w" -o dist\DinoMusic.exe ./cmd/dinomusic
```

如需重新生成 `.exe` 图标资源文件（`cmd/dinomusic/rsrc_windows_amd64.syso`）：
```powershell
go run github.com/akavel/rsrc -arch amd64 -ico assets\dino_idle.ico -o cmd\dinomusic\rsrc_windows_amd64.syso
```

### 项目结构

```text
DinoMusic/
├── assets/                     # 红色小恐龙图标与 Logo
├── cmd/dinomusic/              # 应用入口与 Windows 图标资源
├── internal/
│   ├── bili/                   # B 站 WBI 签名、搜索、专辑解析、流式音频与歌词
│   ├── server/                 # 本地同源 HTTP 代理服务
│   ├── storage/                # state.json 持久化与开机自启
│   └── ui/                     # 纯 Win32 DWM 透明窗、WebView2、托盘与热键
├── web/                        # 原生前端（4 套设备皮肤 + 纯粹歌词模式）
├── embed.go                    # 静态资源与图标内嵌声明
├── LICENSE
└── README.md
```

---

## 📄 免责声明与开源协议

- 本项目仅供个人学习、桌面交互美学研究与日常听歌使用，音频与封面均实时代理自 Bilibili 公开接口，不提供任何音频下载或本地离线破解功能。
- 本项目基于 [MIT License](LICENSE) 开源。
