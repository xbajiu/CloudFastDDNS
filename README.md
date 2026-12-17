<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/logo-light.svg">
    <img alt="CloudFastDDNS" src="assets/logo-light.svg" height="30" align="absmiddle">
  </picture>
  &nbsp;CloudFastDDNS OpenWrt &amp; LuCI
</h1>

> 📌 **分支说明**：
> - `openwrt`（当前）：OpenWrt 核心包（[cloudfastddns](cloudfastddns)）与现代 JS LuCI 界面（[luci-app-cloudfastddns](luci-app-cloudfastddns)，已内置简体中文语言包）
> - [`main`](https://github.com/xbajiu/CloudFastDDNS/tree/main)：全平台源码与统一 **[Releases](../../releases)** 发布（Windows / Linux / OpenWrt `.ipk` & `.apk`）
> - [`docker`](https://github.com/xbajiu/CloudFastDDNS/tree/docker)：Docker 容器镜像（`xbajiu/cloudfastddns`）


---

## 📦 支持架构与包名

所有官方安装包统一在 **[GitHub Releases](../../releases)** 下载，每个平台仅需安装对应主程序包 + 通用 LuCI 包（2 个文件，简体中文已合入 `luci-app-cloudfastddns`）：

| 路由器架构 | 常见机型 | OpenWrt 24.10 及更早 (`.ipk`) | OpenWrt 25.12+ (`.apk`) |
| :--- | :--- | :--- | :--- |
| `x86_64` | 软路由 / 虚拟机 | `openwrt_cloudfastddns_x86_64.ipk` | `openwrt_cloudfastddns_x86_64.apk` |
| `aarch64_generic` | R4S / N1 / 树莓派 | `openwrt_cloudfastddns_aarch64_generic.ipk` | `openwrt_cloudfastddns_aarch64_generic.apk` |
| `aarch64_cortex-a53` | MT7981 / MT7986 / IPQ60xx | `openwrt_cloudfastddns_aarch64_cortex-a53.ipk` | `openwrt_cloudfastddns_aarch64_cortex-a53.apk` |
| `arm_cortex-a7_neon-vfpv4` | IPQ40xx / 树莓派 2 | `openwrt_cloudfastddns_arm_cortex-a7_neon-vfpv4.ipk` | `openwrt_cloudfastddns_arm_cortex-a7_neon-vfpv4.apk` |
| `mipsel_24kc` | MT7621 / Newifi D2 | `openwrt_cloudfastddns_mipsel_24kc.ipk` | `openwrt_cloudfastddns_mipsel_24kc.apk` |
| **LuCI 界面（含中文）** | **全架构通用** | `luci-app-cloudfastddns.ipk` | `luci-app-cloudfastddns.apk` |

---

## 🚀 安装步骤

将对应架构的主程序包与通用 LuCI 包上传到路由器 `/tmp/` 目录后执行：

- **OpenWrt 24.10 及更早（`opkg`）**：
  ```sh
  opkg update
  opkg install /tmp/openwrt_cloudfastddns_*.ipk /tmp/luci-app-cloudfastddns.ipk
  ```
- **OpenWrt 25.12+（`apk`）**：
  ```sh
  apk update
  apk add --allow-untrusted /tmp/openwrt_cloudfastddns_*.apk /tmp/luci-app-cloudfastddns.apk
  ```

刷新浏览器后进入路由器后台 **服务 → CloudFastDDNS**。

### OpenWrt 源码 Feed 编译

在 OpenWrt SDK 或源码目录 `feeds.conf.default` 添加：

```text
src-git cloudfastddns https://github.com/xbajiu/CloudFastDDNS.git;openwrt
```

```sh
./scripts/feeds update cloudfastddns
./scripts/feeds install -a -p cloudfastddns
make menuconfig   # LuCI -> 3. Applications -> luci-app-cloudfastddns
make package/luci-app-cloudfastddns/compile V=s
```

---

## 🧩 界面与功能

- **概览**：服务运行状态、版本/`cfst` 核心状态、服务启停、立即执行测速、一键打开 **`9909` Web 控制台**、端口/监听地址快捷设置与 Top 10 优选 IP 结果榜。
- **IP 段规则**：在线编辑并保存 `ip.txt` 与 `ipv6.txt`。
- **维护与日志**：UCI 服务与数据目录配置（默认 `/etc/cloudfastddns`）、权限修复、重新拉取 `cfst`、`config.conf` 导出及 `run.log`/系统日志查看。
