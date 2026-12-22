# KindleInkOS · 面向 Kindle Paperwhite 3 (KPW3) 的轻量级自研用户态固件

专为 **Kindle Paperwhite 3（Wario / DP75SDI / 1072×1448 300 PPI / Linux 3.0.35）** 设计的单文件静态原生用户态固件系统。

## 核心特性

- **零砖风险、最低性能开销**：保留原厂 Linux 3.0.35 内核及 EPDC 墨水屏驱动，停用重型亚马逊 Java 框架（释放 250–350 MB RAM）；直接 `mmap` `/dev/fb0` 调用 Lab126 Wario `MXCFB_SEND_UPDATE` 实现 `DU` 极速局刷、`GC16` 16 阶灰度局刷与防残影全刷；内置 `rtcwake` 定时深度休眠与 3 次异常自动恢复原厂系统看门狗。
- **纯 Wi-Fi 零第三方直连 + 自建聚合服务器双模式**：
  - **服务器性能监控**：内置纯 Go SSH 客户端直连 Linux 服务器（服务器零安装、零 Agent），同时也支持 HTTP JSON 与哪吒 API；
  - **AI 额度余额监控**：支持 DeepSeek 官方直连余额 API、Codex 5 小时 + 周总额度直连（`codex_wham` / OpenAI Costs）、Antigravity（Gemini 统一额度 + 第三方模型 5 小时/周额度进度条，支持 SSH 执行 `agy usage --json` 或标准 JSON）；
  - **天气 & 日程日历**：直连 Open-Meteo / 和风天气，内置 RFC 5545 `.ics` 日历解析器（支持 Basic Auth 与重复规则）；
  - **统一聚合模式**：可在设置中配置一台自有服务器（`/api/bundle`，项目自带 `tools/server-probe`）一站式提供服务器监控、AI 额度与日程。
- **设置页二维码 + 内置 Wi-Fi 网页配网中心**：Kindle 屏幕直接生成二维码，同一 Wi-Fi 手机扫码即可可视化配置服务器 SSH、AI 凭据、`.ics` 日历并直接上传自定义省电封面，保存后即时热加载。
- **三套精绘 300 PPI 省电时钟封面 + 自定义图片 16 阶抖动**：内置瑞士精密机械表盘、经典机械翻页时钟、水墨远山时钟；放入任意 `.png`/`.jpg` 至 `covers/` 目录即可自动中心裁剪并做 16 阶 Floyd-Steinberg 抖动轮播。
- **一键无缝切换微信读书（KOReader + `weread.koplugin`）**：底栏和首页一键拉起 KOReader，退出阅读自动回到自定义面板。

## 1072×1448 墨水屏实机效果预览

| 综合仪表盘 | 日历与日程 | AI 额度 & 服务器监控 |
| :---: | :---: | :---: |
| ![Dashboard](preview/01_dashboard.png) | ![Calendar](preview/02_calendar.png) | ![Monitors](preview/03_monitors.png) |

| 瑞士精密机械表盘封面 | 经典机械翻页时钟封面 | 水墨远山封面 |
| :---: | :---: | :---: |
| ![Chrono](preview/04_cover_chrono.png) | ![Flip](preview/04_cover_flip.png) | ![Ink](preview/04_cover_ink.png) |

| 系统与电源设置 | 扫码配网与数据源配置 |
| :---: | :---: |
| ![Settings](preview/05_settings.png) | ![ServerConfig](preview/06_server_config.png) |

## 快速开始（Windows 模拟器 & ARMv7 交叉编译）

> KPW3 原厂内核为 Linux 3.0.35，构建脚本固定使用 `GOTOOLCHAIN=go1.23.12` 纯静态交叉编译（`CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7`），内嵌 Mozilla 根证书与 IANA 时区库，零外部动态库依赖。

```powershell
# 1. 编译 Windows 模拟器 + KPW3 静态 ARMv7 固件 + 可选 Linux 服务端探针 + Kindle 部署包
.\build.ps1

# 2. 启动交互式白色 KPW3 1072×1448 浏览器模拟器
.\dist\inkos-sim.exe -sim -addr 127.0.0.1:18765
# 浏览器打开 http://127.0.0.1:18765 （配网中心：http://127.0.0.1:18765/config）

# 3. 导出全部页面的 1072×1448 全分辨率 PNG 预览
.\dist\inkos-sim.exe -export-preview .\preview
```

## 文档

- [KPW3 越狱、KOReader 微信读书与固件部署指南](docs/DEPLOY_KPW3.md)
- [Wi-Fi 数据源与标准 JSON 协议规范（SSH / DeepSeek / Codex / Antigravity / Bundle）](docs/API_SPEC.md)
