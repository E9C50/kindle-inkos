# KindleInkOS 2.0 · 面向 Kindle Paperwhite 3 (KPW3) 的独立自研用户态固件系统

专为 **Kindle Paperwhite 3（Wario / DP75SDI / 1072×1448 300 PPI / Linux 3.0.35）** 打造的**独立开机直进**、**零第三方依赖**的单文件静态原生固件系统。

## 核心特性（v2.0 全面升级）

- **彻底脱离亚马逊原厂界面，开机直进独立系统（防变砖可逆）**：
  - 保留原厂 Linux 3.0.35 内核对 EPDC 墨水屏波形、MAX77696 电源与 Wi-Fi/USB 驱动的调校，但通过安全 Upstart 引导接管**开机直接加载 KindleInkOS**，不再启动重型亚马逊 Java 框架与 `lab126_gui`（释放 250–350 MB RAM，开机更快、功耗更低）；
  - 内置三重防变砖保护：原始 Upstart 配置双份备份、插入 USB 在根目录创建空文件 `/mnt/us/DISABLE_INKOS` 即刻恢复原厂系统、20 秒内连续异常退出 3 次自动看门狗回退原厂界面。
- **100% 自研原生微信读书（基于官方接口，彻底告别 KOReader / 第三方阅读器）**：
  - 纯 Go 实现微信读书官方协议客户端：官方微信扫码登录（`/api/auth/getLoginUid` + `getLoginInfo` + Skill `apikeyGet`）、官方 Gateway 云端书架同步（`/api/agent/gateway` + 16 阶抖动书籍封面）、章节目录与加密正文分片解码、阅读进度与时长云端同步；
  - 兼顾本地 `.epub` / `.txt` 电子书扫描直读；
  - **Kindle 官方级 300 PPI 阅读器体验**：2em 段首缩进、中文避头尾标点禁则、英文按词折行；右侧/左滑翻下一页、左侧/右滑上一页、轻触中央呼出顶/底浮动工具栏、分页章节目录、`Aa` 实时排版设置（5 档字号 / 3 档行距 / 3 档边距 / 抗残影全刷频率）。
- **全局官方风格下拉控制中心 + 全局夜间反色**：
  - 在**任意页面（含全屏阅读器内）**顶部下滑或轻触状态栏，即可拉出官方风格控制中心：飞行模式、Wi-Fi 开关、全局夜间黑底反色（自动保护二维码保持白底黑码，黑暗模式下手机扫码依然秒识别！）、24 级精细前光亮度滑动条与 5 档快捷亮度、立即同步、全刷清残影、USB 传书存储模式、一键进入省电封面。
- **纯 Wi-Fi 零第三方直连 + 自建聚合服务器双模式**：
  - **服务器性能监控**：纯 Go SSH 零安装直连 Linux 服务器（无需在服务器装任何 Agent），兼容 HTTP JSON 与哪吒 API；
  - **AI 额度余额监控**：DeepSeek 官方余额直连、Codex 5 小时 + 周总额度进度条、Antigravity（Gemini 统一额度 + 第三方模型 5 小时/周额度进度条 + AI Credits）；
  - **天气 & 日程日历**：Open-Meteo / 和风天气直连，内置 RFC 5545 `.ics` 解析器；
  - **内置 Wi-Fi 扫码网页配网中心**：屏幕生成二维码，手机扫码可视化配置服务器 SSH、AI 凭据、微信读书凭据、`.ics` 日历及自定义省电封面上传。
- **三套精绘 300 PPI 省电时钟封面 + 自定义图片 16 阶抖动**：内置瑞士精密机械表盘、经典机械翻页时钟、水墨远山时钟，支持自定义 `covers/` 图片自动裁剪抖动轮播。

## 1072×1448 墨水屏实机效果预览

| 综合仪表盘 | 全局下拉控制中心 | 原生微信读书书架 |
| :---: | :---: | :---: |
| ![Dashboard](preview/01_dashboard.png) | ![ControlCenter](preview/07_control_center.png) | ![WeReadShelf](preview/08_weread_shelf.png) |

| 官方扫码登录弹窗 | 300 PPI 全屏阅读器 | 浮动阅读工具栏 |
| :---: | :---: | :---: |
| ![WeReadQR](preview/09_weread_qr.png) | ![ReaderPage](preview/10_reader_page.png) | ![ReaderToolbar](preview/11_reader_toolbar.png) |

| Aa 实时排版设置 | 分页章节目录 | 夜间黑底反色阅读 |
| :---: | :---: | :---: |
| ![ReaderAa](preview/12_reader_aa.png) | ![ReaderTOC](preview/13_reader_toc.png) | ![ReaderDark](preview/14_reader_dark.png) |

| 日历与日程 | AI 额度 & 服务器监控 | 扫码配网与数据源配置 |
| :---: | :---: | :---: |
| ![Calendar](preview/02_calendar.png) | ![Monitors](preview/03_monitors.png) | ![ServerConfig](preview/06_server_config.png) |

| 瑞士精密机械表盘封面 | 经典机械翻页时钟封面 | 水墨远山封面 |
| :---: | :---: | :---: |
| ![Chrono](preview/04_cover_chrono.png) | ![Flip](preview/04_cover_flip.png) | ![Ink](preview/04_cover_ink.png) |

## 快速开始（Windows 模拟器 & ARMv7 交叉编译）

> KPW3 原厂内核为 Linux 3.0.35，构建脚本固定使用 `GOTOOLCHAIN=go1.23.12` 纯静态交叉编译（`CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7`），内嵌 Mozilla 根证书与 IANA 时区库，零外部动态库依赖。

```powershell
# 1. 编译 Windows 模拟器 + KPW3 静态 ARMv7 固件 + 可选 Linux 服务端探针 + Kindle 部署包
.\build.ps1

# 2. 启动交互式白色 KPW3 1072×1448 浏览器模拟器（支持上下/左右手势滑动与控制中心）
.\dist\inkos-sim.exe -sim -addr 127.0.0.1:18765
# 浏览器打开 http://127.0.0.1:18765 （配网中心：http://127.0.0.1:18765/config）

# 3. 导出全部 14 张 1072×1448 全分辨率 PNG 预览
.\dist\inkos-sim.exe -export-preview .\preview
```

## 文档

- [KPW3 越狱、开机直进独立系统安装与安全恢复指南](docs/DEPLOY_KPW3.md)
- [Wi-Fi 数据源与标准 JSON 协议规范（SSH / DeepSeek / Codex / Antigravity / Bundle）](docs/API_SPEC.md)
