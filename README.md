# 🌐 CloudFastDDNS (OpenWrt / LuCI 分支)

> 📌 **分支导航**：
> - `openwrt`（当前分支）：OpenWrt 路由器原生运行与后续 `luci-app-cloudfastddns` 开发分支
> - [`main`](https://github.com/xbajiu/CloudFastDDNS/tree/main)：Windows / Linux / Armbian / OpenWrt 全平台源码与 Releases 发布
> - [`docker`](https://github.com/xbajiu/CloudFastDDNS/tree/docker)：Docker 容器镜像版（`xbajiu/cfstddns`）

纯 Go 单二进制 Cloudflare 优选 IP 自动 DDNS 工具的 **OpenWrt 专属分支**：零 Python / Bash / `jq` / `curl` 依赖，内置 Web 控制台（端口 `9909`）、Cron 定时调度、Cloudflare 单/多 IP DDNS、`/etc/hosts` 同步与多渠道推送；首次启动按路由器架构独立拉取 `cfst`（[XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest)）。

---

## 📦 支持的 OpenWrt 架构

| 路由器架构 | Releases 对应压缩包 |
| :--- | :--- |
| `x86_64` 软路由 | `cloudfastddns_linux_amd64.tar.gz` |
| `aarch64` / `arm64`（如 N1 / RK3328 / R4S / 树莓派） | `cloudfastddns_linux_arm64.tar.gz` |
| `armv7` 32位 ARM | `cloudfastddns_linux_armv7.tar.gz` |
| `mipsel` / `mipsle`（如 MT7621） | `cloudfastddns_openwrt_mipsle.tar.gz` |
| `mips` (BE) | `cloudfastddns_openwrt_mips.tar.gz` |
| `mips64` / `mips64el` | `cloudfastddns_openwrt_mips64*.tar.gz` |

---

## 🚀 OpenWrt 安装与自启 (`procd`)

解压下载包（或从源码编译放入本分支的 [packaging/openwrt](packaging/openwrt) 同级目录）后执行：

```sh
sh openwrt/install-openwrt.sh
```

安装脚本会自动完成：
- 安装主程序到 `/usr/bin/cloudfastddns`
- 安装 `procd` 守护脚本到 `/etc/init.d/cloudfastddns` 并开启开机自启
- 配置与测速数据统一保存在 `/etc/cloudfastddns`（包含 `config.conf`、`cf_ddns/cfst`、`run.log`、`result.csv`）

常用服务管理命令：

```sh
/etc/init.d/cloudfastddns start
/etc/init.d/cloudfastddns stop
/etc/init.d/cloudfastddns restart
```

启动后浏览器访问 `http://<路由器IP>:9909` 即可使用内置 Web 控制台。

---

## 🧩 后续计划

本分支将持续用于开发 **`luci-app-cloudfastddns`**（OpenWrt LuCI 菜单配置、服务启停联动与 `.ipk` 打包）。
