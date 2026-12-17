<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset="assets/logo-light.svg">
    <img alt="CloudFastDDNS" src="assets/logo-light.svg" height="30" align="absmiddle">
  </picture>
  &nbsp;CloudFastDDNS Docker 版
</h1>

> 📌 **分支说明**：
> - `docker`（当前）：多架构 Docker 容器版（`xbajiu/cloudfastddns`，`linux/amd64`、`linux/arm64`、`linux/arm/v7`）
> - [`main`](https://github.com/xbajiu/CloudFastDDNS/tree/main)：全平台源码与统一 **[Releases](https://github.com/xbajiu/CloudFastDDNS/releases)** 发布（Windows / Linux / OpenWrt `.ipk` & `.apk`）
> - [`openwrt`](https://github.com/xbajiu/CloudFastDDNS/tree/openwrt)：OpenWrt 原生安装包与现代 JS LuCI 界面（`luci-app-cloudfastddns`）


---

## 🚀 快速运行

### 使用 Docker Hub 镜像

```bash
docker run -d \
  --name cloudfastddns \
  --restart unless-stopped \
  -p 9909:9909 \
  -v /opt/cloudfastddns:/opt/cloudfastddns \
  -e TZ=Asia/Shanghai \
  -e PORT=9909 \
  -e DATA_DIR=/opt/cloudfastddns \
  xbajiu/cloudfastddns:latest
```

### 使用 Docker Compose 从源码构建

```bash
git clone -b docker https://github.com/xbajiu/CloudFastDDNS.git
cd CloudFastDDNS
docker compose up -d --build
```

启动后浏览器打开 `http://<服务器IP>:9909` 完成配置与测速即可（初始默认登录账号与密码均为 `admin`）。

---

## 📁 目录与环境变量

| 路径 / 变量 | 说明 |
| :--- | :--- |
| `/opt/cloudfastddns/config.conf` | 主配置文件（与 Web 控制台互通） |
| `/opt/cloudfastddns/run.log` | 运行日志 |
| `/opt/cloudfastddns/.ran_before` | `cfst` 初始化完成标记 |
| `/opt/cloudfastddns/cf_ddns/cfst` | 首次启动自动下载的测速核心 |
| `/opt/cloudfastddns/cf_ddns/ip.txt` / `ipv6.txt` | Cloudflare IPv4 / IPv6 优选 IP 段 |
| `TZ` / `PORT` / `DATA_DIR` | 时区（`Asia/Shanghai`）/ Web 端口（`9909`）/ 数据目录（`/opt/cloudfastddns`） |
