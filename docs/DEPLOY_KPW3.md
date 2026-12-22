# Kindle Paperwhite 3 (KPW3 / G090KB) 独立系统部署指南（KindleInkOS 2.0）

## 一、设备越狱准备（一次性操作）

目标设备：**Kindle Paperwhite 3（第 7 代白色 Wi-Fi 版，序列号前缀 `G090KB`，官方最终固件 `5.16.2.1.1`）**。

1. 将 Kindle 连接电脑（确认 U 盘盘符可见），完成 **WinterBreak / WinterBreak2** 越狱并安装 **Universal Hotfix**（越狱完成后只需一次即可永久保留 root 权限）。
2. **不再需要安装 KOReader 或任何第三方微信读书插件**：KindleInkOS 2.0 已内置 100% 自研 Go 微信读书官方协议客户端与 300 PPI 中文阅读器。

---

## 二、部署 KindleInkOS 2.0 固件文件

1. 在电脑运行 `.\build.ps1`，生成完整的 `dist\kindle-deploy\` 目录。
2. 将 `dist\kindle-deploy\inkos\` 和 `dist\kindle-deploy\extensions\` 复制到 Kindle 根目录（即 `/mnt/us/inkos/` 和 `/mnt/us/extensions/`）。
3. 建议将清晰的中文字体（如 `Deng.ttf` / `Dengb.ttf` / `CascadiaMono.ttf`）放入 `/mnt/us/inkos/fonts/`；若不放，固件也会自动回退读取 Kindle 内置中文字体。
4. 可随时将自定义 `.png`/`.jpg` 封面图片放入 `/mnt/us/inkos/covers/`，或将本地 `.epub`/`.txt` 电子书放入 `/mnt/us/documents/`。

---

## 三、启用「开机直进独立系统」（彻底脱离亚马逊原厂界面）

KindleInkOS 2.0 提供了一键独立开机接管脚本，安装后每次开机都会**跳过亚马逊 Java 框架（`framework`）、原生 GUI（`lab126_gui`）与 OTA 更新器（`otaupd`）**，直接进入 KindleInkOS 主界面：

- **方式 A（推荐，直接点选）**：首次通过 KUAL 或书架脚本打开 `KindleInkOS 2.0`，或通过 KUAL 选择：
  `KindleInkOS 2.0 独立系统 → 安装开机直进独立系统（彻底跳过亚马逊原厂界面）`，随后重启 Kindle 即可！
- **方式 B（SSH / 终端命令行）**：
  ```sh
  sh /mnt/us/inkos/install_standalone_boot.sh
  reboot
  ```

安装脚本会自动：
1. 将原厂 `/etc/upstart/lab126_gui.conf`、`framework.conf`、`otaupd.conf` 原封不动双份备份至 `/etc/upstart/inkos_backup/` 与 `/mnt/us/inkos/stock_upstart_backup/`；
2. 动态读取当前固件 `lab126_gui.conf` 的精确启动触发条件写入 `/etc/upstart/kindle-inkos-standalone.conf`；
3. 将亚马逊原生界面任务改写为仅响应显式事件 `start on inkos_start_stock_ui`（平时开机绝不启动，紧急恢复或点击「临时返回原厂系统」时瞬间拉起）；
4. 执行 `initctl list` 自检校验，若有任何异常立刻自动回滚，绝不变砖。

---

## 四、使用原生微信读书与下拉控制中心

- **全局下拉控制中心**：在任意页面（包括正在全屏读书时）从屏幕顶部向下滑动，或点击顶部状态栏「控制中心 ▼」，即可呼出：飞行模式、Wi-Fi、全局夜间黑底反色、24 级前光亮度滑块、一键同步、全刷清残影、USB 传书与省电封面。
- **微信读书官方扫码登录**：进入底栏「微读」→ 点击「微信扫码登录」→ 用手机微信扫一扫确认，自动同步你的云端书架、封面、章节正文与阅读进度。
- **阅读器操作**：轻触右侧或左滑下一页、轻触左侧或右滑上一页、轻触中央呼出顶/底浮动工具栏（支持分页目录、`Aa` 字号/行距/页边距/全刷频率调节、一键切换夜间黑底）。

---

## 五、防变砖与安全恢复机制

1. **USB 传书始终可用**：独立开机接管保留了 `volumd` 底层守护进程；随时可在下拉控制中心点击「USB 传书」或直接插线连接电脑管理文件。
2. **一秒临时返回原厂系统**：在「设置」页点击「临时返回原厂系统」即可不重启直接拉起亚马逊原厂界面。
3. **紧急逃生开关（Kill Switch）**：无论任何情况下，只需通过 USB 连电脑在 Kindle 根目录新建一个空文件 `DISABLE_INKOS`（即 `/mnt/us/DISABLE_INKOS`），长按电源键重启，Kindle 即刻自动恢复原厂系统启动。
4. **完全卸载独立引导**：运行 `sh /mnt/us/inkos/uninstall_standalone_boot.sh`（或在 KUAL 点选「卸载开机直进」），即可 100% 还原所有原厂 Upstart 文件。
