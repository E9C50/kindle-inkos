# KindleInkOS · 面向 Kindle Paperwhite 3 (KPW3) 的独立自研用户态固件系统

专为 **Kindle Paperwhite 3（Wario / DP75SDI / 1072×1448 300 PPI / Linux 3.0.35）** 打造的**独立开机直进**、**零第三方依赖**的单文件静态原生固件系统。

## 核心特性

- **彻底脱离亚马逊原厂界面，开机直进独立系统（防变砖可逆）**：
  - 保留原厂 Linux 3.0.35 内核对 EPDC 墨水屏波形、MAX77696 电源与 Wi-Fi/USB 驱动的调校，通过安全 Upstart 引导接管**开机直接加载 KindleInkOS**，不再启动重型亚马逊 Java 框架与 `lab126_gui`（释放 250–350 MB RAM，开机更快、功耗更低）；
  - 内置三重防变砖保护：原始 Upstart 配置双份备份、插入 USB 在根目录创建空文件 `/mnt/us/DISABLE_INKOS` 即刻恢复原厂系统、20 秒内连续异常退出 3 次自动看门狗回退原厂界面。
- **Carta E-Ink 硬件级显示与字体优化**：
  - 原生调用 Wario EPDC `REAGL` / `GC16_FAST` / `GC16` 波形与 `MXCFB_WAIT_FOR_UPDATE_COMPLETE` 硬件围栏，彻底消除画面重叠残影与静置闪屏；
  - **夜间模式零白闪**：黑底反色状态下自动切换 KPW3 Carta 原生 `WAVEFORM_MODE_GL16_INV` 局部波形，翻页与交互不再闪白屏；
  - 300 PPI 微软雅黑亚像素浓墨加深渲染（支持 `标准 / 浓墨 / 特粗` 3 档墨色）与全站标签光学垂直居中排版。
- **100% 自研原生微信读书（基于官方接口，彻底告别 KOReader / 第三方阅读器）**：
  - 纯 Go 实现微信读书官方协议客户端：微信扫码登录、Skill API Key 自动获取、云端书架与 16 阶抖动封面同步、章节目录与加密正文分片解码、阅读进度与时长云端同步，同时兼容本地 `.epub` / `.txt` 直读；
  - **Kindle 官方级 300 PPI 阅读器体验**：2em 段首缩进、中文避头尾标点禁则、左右点击/滑动翻页、中央浮动工具栏、分页章节目录、`Aa` 实时排版（5 档字号 / 3 档行距 / 3 档边距 / 3 档墨色 / 抗残影全刷频率）。
- **全局下拉控制中心 + 顶部精简状态栏**：
  - 顶部状态栏居中「控制中心 ▼」，右侧紧凑展示当前时间、Wi-Fi 与电量；任意页面（含全屏阅读器）下拉即可调节飞行模式、Wi-Fi、全局夜间反色（自动保护二维码白底黑码）、KPW3 `lipc powerd` 24 级真实前光亮度、立即同步、全刷清残影、USB 传书与一键进入封面。
- **可折叠互动日历 & 纯 Wi-Fi 零第三方数据监控**：
  - **互动日历**：默认展开完整月历，支持点击右上角「简洁折叠 ▲」切换为单行周历 + 超大日程区；**点击任意日期**即时筛选并展示当日详细日程；支持 RFC 5545 `.ics` 订阅；
  - **AI 额度余额监控**：DeepSeek 官方实时余额、Codex 官方 `wham/usage`（自动识别 5 小时 / 周窗口与 `Prolite` 套餐，支持 OAuth Refresh Token 自动续期）、Antigravity（Gemini 统一额度 + 第三方模型 5h/周额度 + AI Credits）；
  - **服务器性能监控**：纯 Go SSH 零安装直连 Linux 服务器采集 CPU / 内存 / 磁盘 / 负载 / 实时网速 / 温度（兼容 HTTP JSON 与哪吒 API）；
  - **内置 Wi-Fi 扫码网页配网中心**：自动放行 Kindle `iptables` 8088 端口，支持手机扫码配置 SSH、`.ics` 日历、封面上传，并内置 Codex Device Code OAuth / `auth.json` 导入与 Antigravity OAuth / SSH `agy` 自动提取。
- **省电时钟封面 · 自动锁屏 · 纯净关机封面**：
  - 内置瑞士精密机械表盘、经典机械翻页时钟、水墨远山时钟及自定义 `covers/` 16 阶抖动轮播；
  - 设置页可自定义**自动锁屏时间**（`1/3/5/10/30分钟/从不`）与**封面熄灯延迟**（`5/15/30秒/常亮`）；封面保持实时分钟走字与 Wi-Fi 在线，支持**左右滑动切图**与**轻触唤醒**；
  - 设置页内置**重启设备**与**安全关机**，关机前自动绘制一张**不含任何文字与图标的纯净 16 阶封面图**（零耗电）。

## 1072×1448 墨水屏实机效果预览（共 19 页）

### 1. 仪表盘 · 控制中心 · AI 额度与服务器监控

| 综合仪表盘 | 全局下拉控制中心 | AI 额度 & 服务器实时监控 |
| :---: | :---: | :---: |
| ![Dashboard](preview/01_dashboard.png) | ![ControlCenter](preview/07_control_center.png) | ![Monitors](preview/03_monitors.png) |

### 2. 可折叠互动日历与当日日程

| 默认完整月历与 14 天日程 | 点击任意日期查看当日日程 | 简洁折叠单行周历（超大日程区） |
| :---: | :---: | :---: |
| ![Calendar](preview/02_calendar.png) | ![CalendarDay](preview/02_calendar_day.png) | ![CalendarCompact](preview/02_calendar_compact.png) |

### 3. 原生微信读书与 300 PPI 阅读器

| 原生微信读书书架 | 官方微信扫码登录 | 300 PPI 浓墨全屏阅读器 |
| :---: | :---: | :---: |
| ![WeReadShelf](preview/08_weread_shelf.png) | ![WeReadQR](preview/09_weread_qr.png) | ![ReaderPage](preview/10_reader_page.png) |

| 浮动阅读工具栏 | Aa 排版与 3 档墨色设置 | 分页章节目录 |
| :---: | :---: | :---: |
| ![ReaderToolbar](preview/11_reader_toolbar.png) | ![ReaderAa](preview/12_reader_aa.png) | ![ReaderTOC](preview/13_reader_toc.png) |

### 4. 夜间无白闪模式 · 系统电源设置 · 扫码网页配网

| 夜间黑底无白闪阅读（GL16_INV） | 系统设置（自动锁屏/熄灯/关机重启） | 扫码配网与数据源配置 |
| :---: | :---: | :---: |
| ![ReaderDark](preview/14_reader_dark.png) | ![Settings](preview/05_settings.png) | ![ServerConfig](preview/06_server_config.png) |

### 5. 省电时钟封面与安全关机纯净封面

| 瑞士精密机械表盘封面 | 经典机械翻页时钟封面 |
| :---: | :---: |
| ![Chrono](preview/04_cover_chrono.png) | ![Flip](preview/04_cover_flip.png) |

| 水墨远山时钟封面 | 安全关机纯净无字封面（0 耗电） |
| :---: | :---: |
| ![Ink](preview/04_cover_ink.png) | ![ShutdownCover](preview/15_shutdown_cover.png) |

## 快速开始（Windows 模拟器 & ARMv7 交叉编译）

> KPW3 原厂内核为 Linux 3.0.35，构建脚本固定使用 `GOTOOLCHAIN=go1.23.12` 纯静态交叉编译（`CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7`），内嵌 Mozilla 根证书与 IANA 时区库，零外部动态库依赖。

```powershell
# 1. 编译 Windows 模拟器 + KPW3 静态 ARMv7 固件 + 可选 Linux 服务端探针 + Kindle 部署包
.\build.ps1

# 2. 启动交互式白色 KPW3 1072×1448 浏览器模拟器（支持上下/左右手势滑动与控制中心）
.\dist\inkos-sim.exe -sim -addr 127.0.0.1:18765
# 浏览器打开 http://127.0.0.1:18765 （配网中心：http://127.0.0.1:18765/config）

# 3. 导出全部 19 张 1072×1448 全分辨率演示 PNG 预览（自动隔离本地私有缓存）
.\dist\inkos-sim.exe -config config.example.json -export-preview .\preview
```

## 文档

- [KPW3 越狱、开机直进独立系统安装与安全恢复指南](docs/DEPLOY_KPW3.md)
- [Wi-Fi 数据源与标准 JSON 协议规范（SSH / DeepSeek / Codex / Antigravity / Bundle）](docs/API_SPEC.md)
