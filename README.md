# 🌐 CloudFastDDNS for OpenWrt (`.ipk` / `.apk` + LuCI)

> 📌 **分支导航**：
> - `openwrt`（当前分支）：OpenWrt 核心包（[cloudfastddns](cloudfastddns)）、现代 JS LuCI 界面（[luci-app-cloudfastddns](luci-app-cloudfastddns)）以及 `.ipk` / `.apk` SDK 自动化构建
> - [`main`](https://github.com/xbajiu/CloudFastDDNS/tree/main)：Windows / Linux / Armbian / OpenWrt 单二进制源码与通用压缩包 Releases
> - [`docker`](https://github.com/xbajiu/CloudFastDDNS/tree/docker)：Docker 容器镜像版（`xbajiu/cfstddns`）

纯 Go 单二进制 Cloudflare 优选 IP 自动 DDNS 工具，提供完整的 OpenWrt 原生集成：**现代 JS LuCI 管理界面（参考 `luci-app-lucky` v3 交互布局）** + **内置 Web 控制台（默认端口 `9909`）** + **首次运行按路由器架构独立拉取 `cfst`**（[XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest)）。

---

## 📦 支持的 OpenWrt 架构与包格式

本分支通过官方 OpenWrt SDK 同时构建两种包格式：
- **`.ipk`（OpenWrt 24.10 及更早 `opkg` 系统）**
- **`.apk`（OpenWrt 25.12+ 及 Snapshot `apk` 系统）**

精简后的主流路由器架构矩阵（移除冷门大端 `mips` 与 `mips64`/`mips64le`）：

| OpenWrt 目标架构 | 适用常见设备 | 独立 tar.gz 包（`main` Release） |
| :--- | :--- | :--- |
| `x86_64` | 软路由 / 工控机 / 虚拟机 | `cloudfastddns_linux_amd64.tar.gz` |
| `aarch64_generic` | NanoPi R4S / N1 / 树莓派 4B 等 ARM64 | `cloudfastddns_linux_arm64.tar.gz` |
| `aarch64_cortex-a53` | MT7981 / MT7986 / IPQ60xx 等路由器 | `cloudfastddns_linux_arm64.tar.gz` |
| `arm_cortex-a7_neon-vfpv4` | IPQ40xx / 树莓派 2 等 32位 ARMv7 | `cloudfastddns_linux_armv7.tar.gz` |
| `mipsel_24kc` | MT7621 / Newifi D2 / K2P 等 | `cloudfastddns_openwrt_mipsle.tar.gz` |

> LuCI 界面包 `luci-app-cloudfastddns` 与简体中文语言包 `luci-i18n-cloudfastddns-zh-cn` 均为全架构通用（`all`），不依赖 Lua 运行环境。

---

## 🚀 安装方法

前往 GitHub **Actions**（`Build OpenWrt IPK & APK Packages` 产物 `cloudfastddns-openwrt-ipk-apk`）或 **Releases** 下载对应格式与架构的安装包，上传至路由器 `/tmp` 目录后安装：

### 1. OpenWrt 24.10 及更早系统（`.ipk` / `opkg`）

```sh
opkg update
opkg install /tmp/cloudfastddns_*.ipk /tmp/luci-app-cloudfastddns_*.ipk /tmp/luci-i18n-cloudfastddns-*.ipk
```

### 2. OpenWrt 25.12+ 系统（`.apk` / `apk`）

```sh
apk update
apk add --allow-untrusted /tmp/cloudfastddns-*.apk /tmp/luci-app-cloudfastddns-*.apk /tmp/luci-i18n-cloudfastddns-*.apk
```

安装完成后刷新路由器 LuCI 页面，在左侧菜单进入 **服务 → CloudFastDDNS**。

### 3. OpenWrt 源码编译（作为自定义 Feed）

在你的 OpenWrt 源码目录 `feeds.conf.default` 中加入：

```text
src-git cloudfastddns https://github.com/xbajiu/CloudFastDDNS.git;openwrt
```

更新并勾选编译：

```sh
./scripts/feeds update cloudfastddns
./scripts/feeds install -a -p cloudfastddns
make menuconfig   # 勾选 LuCI -> 3. Applications -> luci-app-cloudfastddns
make package/luci-app-cloudfastddns/compile V=s
```

---

## 🧩 LuCI 界面功能说明

进入 **服务 → CloudFastDDNS** 后包含 3 个标签页（支持并排 / 垂直布局切换与浅色 / 深色主题自适应）：

1. **概览（Overview）**
   - 服务状态徽章、主程序/架构/版本/`cfst` 核心状态、当前任务阶段、定时调度信息
   - 服务控制（启动 / 重启 / 停止）与测速任务快捷控制（立即执行优选 / 终止当前任务）
   - 内置 **Web 控制台（`9909`）一键直达按钮**与快捷端口/监听地址设置
   - 最新优选 IP Top 10 测速榜及一键复制 IP
2. **IP 段规则（IP lists）**
   - 在线查看、编辑并保存数据目录中的 `ip.txt`（IPv4 网段）与 `ipv6.txt`（IPv6 网段）
3. **维护与日志（Maintenance & Logs）**
   - UCI 服务开关、端口、监听地址、数据存储目录（默认 `/etc/cloudfastddns`）与系统日志转发开关
   - 修复执行权限、一键重新拉取 `cfst`、`config.conf` 配置文件导出备份
   - 实时查看、复制及清空 `run.log` 与 OpenWrt `logread` 系统日志

> 💡 完整的 Cloudflare API 凭据、DDNS 域名列表、Hosts 同步、测速参数（端口/线程/延迟/速度阈值）及多渠道通知推送均保留在内置 `9909` Web 控制台中配置，两端配置实时互通。
