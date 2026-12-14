# 🐳 CloudFastDDNS (Docker Go 版)

> 📌 **分支导航**：
> - `docker`（当前分支）：Docker 容器镜像构建与部署版（Go 单二进制 + `alpine:3.19`）
> - [`main`](https://github.com/xbajiu/CloudFastDDNS/tree/main)：Windows / Linux / Armbian / OpenWrt 原生可执行文件与 Releases 下载
> - [`openwrt`](https://github.com/xbajiu/CloudFastDDNS/tree/openwrt)：OpenWrt 专属部署与 LuCI 集成开发分支

基于 Go 单二进制重写的轻量 Docker 版 Cloudflare 优选 IP 自动 DDNS 工具：内置 **Web 控制台（默认端口 `9909`）**、**Cron 定时调度**、**Cloudflare（单 IP / 多 IP）DDNS**、**`/etc/hosts` 安全同步**、**多渠道消息推送**；容器首次运行根据当前架构自动独立拉取 `cfst`（[XIU2/CloudflareSpeedTest](https://github.com/XIU2/CloudflareSpeedTest)）并持久化到 `/opt/cloudfastddns`。

镜像内无 Python、Bash、jq、curl、dcron 依赖，多阶段静态编译自 `alpine:3.19`，支持 `linux/amd64`、`linux/arm64`、`linux/arm/v7`。

---

## ✨ 核心特性

- **极简轻量容器**：多阶段 Go 静态编译运行在 `alpine:3.19`，仅保留 `ca-certificates` 与 `tzdata`。
- **独立拉取 `cfst`**：首次启动/运行按容器架构自动下载 `cfst` 并持久化保存至 `/opt/cloudfastddns/cf_ddns/cfst`（支持 `PROXY` 代理加速与失败回退直连）。
- **Web 控制台 (`9909`)**：可视化修改 `config.conf`、手动启停测速任务、实时清洗后的测速进度日志、优选 IP 结果榜与一键复制。
- **内置定时调度**：纯 Go 内置 5 段 Cron 调度器，保存配置立即生效。
- **安全同步 `/etc/hosts`**：原地覆写 CloudFastDDNS 托管区块，避免 Docker 挂载 `/etc/hosts` 时触发 `Resource busy`。
- **多渠道消息推送**：支持 Telegram、PushPlus、Server 酱、PushDeer、企业微信、Synology Chat。

---

## 🐳 快速部署

### 方式一：使用 Docker Hub 镜像（推荐）

```bash
docker run -d \
  --name cloudfastddns \
  --restart unless-stopped \
  -p 9909:9909 \
  -v /opt/cloudfastddns:/opt/cloudfastddns \
  -e TZ=Asia/Shanghai \
  -e PORT=9909 \
  -e DATA_DIR=/opt/cloudfastddns \
  xbajiu/cfstddns:latest
```

### 方式二：使用 Docker Compose 从源码构建

```bash
git clone -b docker https://github.com/xbajiu/CloudFastDDNS.git
cd CloudFastDDNS
docker compose up -d --build
```

部署完成后浏览器打开 `http://<服务器IP>:9909`，填写域名与 Cloudflare 邮箱 / Global API Key 保存运行即可。

---

## 📁 持久化目录与环境变量

持久化数据统一映射在宿主机 **`/opt/cloudfastddns`** 目录：

| 路径 / 变量 | 默认值 / 说明 |
| :--- | :--- |
| `/opt/cloudfastddns/config.conf` | 主配置文件（Web 控制台与手动编辑互通） |
| `/opt/cloudfastddns/run.log` | 运行日志 |
| `/opt/cloudfastddns/.ran_before` | `cfst` 首次初始化完成标记 |
| `/opt/cloudfastddns/cf_ddns/cfst` | 持久化保存的测速核心可执行文件 |
| `/opt/cloudfastddns/cf_ddns/result.csv` | 最新一次测速完整结果 |
| `/opt/cloudfastddns/cf_ddns/ip.txt` / `ipv6.txt` | Cloudflare IPv4 / IPv6 优选 IP 段（支持自定义） |
| `TZ` / `PORT` / `DATA_DIR` | 时区（`Asia/Shanghai`）/ Web 端口（`9909`）/ 数据目录（`/opt/cloudfastddns`） |
