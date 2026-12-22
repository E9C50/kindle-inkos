# Kindle Paperwhite 3 (KPW3 / G090KB) 部署指南

## 一、准备工作（越狱 + KUAL + KOReader + 微信读书）

你的设备是 **Kindle Paperwhite 3（第 7 代白色 Wi-Fi 版，序列号前缀 `G090KB`）**，官方最终固件停在 `5.16.2.1.1`，全版本均可越狱。

1. **解锁 Kindle 进入 USB 驱动器模式**：解锁屏幕并连接数据线，确认电脑盘符 `D:\` 可读；在 Kindle 上打开 `设置 → 全部设置 → 设备选项 → 设备信息` 查看固件版本号，并开启**飞行模式**避免意外更新。
2. **完成越狱与基础组件**（参考官方最新指南 `https://kindlemodding.org`）：
   - 推荐优先使用 **WinterBreak**（或 `5.14.3 ~ 5.16.2.1.1` 可选 **LanguageBreak**）完成越狱；
   - 安装 **Hotfix**、**MRPI**、**KUAL (Coplate 版)**，并安装 `renameotabin` 禁止后台 OTA 更新。
3. **安装 KOReader 与微信读书轻量插件 (`weread.koplugin`)**：
   - 下载适用于 Kindle 的 **KOReader (`koreader-kindlepw2-*.zip`)**，将 `koreader/` 和 `extensions/koreader/` 解压到 Kindle 根目录（即 `/mnt/us/koreader/`）。
   - 下载 `finlater/weread.koplugin`（如 `v1.7.1`），解压确保目录结构为：
     ```text
     D:\koreader\plugins\weread.koplugin\_meta.lua
     D:\koreader\plugins\weread.koplugin\main.lua
     ...
     ```
     *(注意不要多嵌套一层 `weread.koplugin/weread.koplugin/`)*。
   - 打开 KOReader 后在顶部菜单 **工具 → 微信读书** 扫码登录即可。

---

## 二、部署 KindleInkOS 自研固件

1. 在电脑上运行 `.\build.ps1`，生成完整的 `dist\kindle-deploy\` 目录。
2. 编辑 `dist\kindle-deploy\inkos\config.json`（填入你的城市坐标、`.ics` 日历链接、DeepSeek API Key、服务器监控 URL 等）。
3. **（可选）放入自定义省电封面与中文字体**：
   - 将你喜欢的图片（`.png` / `.jpg`）放入 `dist\kindle-deploy\inkos\covers\`；
   - 固件会自动查找 Kindle 系统自带中文字体（`/usr/java/lib/fonts/STHeitiMedium.ttf` 等）；如果希望和电脑模拟器完全一致的排版风格，也可将 `Deng.ttf` / `NotoSansSC-Regular.ttf` 拷贝到 `inkos\fonts\font.ttf`。
4. 将 `dist\kindle-deploy\` 下的 `inkos/` 和 `extensions/` 全部拷贝到 Kindle 根目录（`D:\`）。
5. 安全弹出 Kindle，打开 **KUAL → KindleInkOS 固件系统 → 启动 InkOS 接管模式**！

---

## 三、安全与防变砖机制

- **零分区刷写**：KindleInkOS 完全运行在用户态，绝不修改内核/Bootloader 分区。
- **一键恢复原厂**：在 InkOS 的「设置」页面点击 **恢复亚马逊原厂界面 / USB 传书** 即可秒回亚马逊系统。
- **紧急逃生开关（Kill Switch）**：若开启了开机自启后想退出，只需在任意时刻进入 USB 或 SSH 在根目录创建空文件 `/mnt/us/DISABLE_INKOS`，重启即可自动恢复原厂系统。
- **崩溃自动回退**：脚本内置看门狗，若固件在 20 秒内连续异常退出 3 次，自动重新拉起亚马逊 `lab126_gui` 与 `framework`。
