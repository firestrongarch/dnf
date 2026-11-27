# PVF Guard

客户端 PVF 校验代理，防止客户端使用旧 PVF 或改过的 PVF 连接游戏服，并提供 PVF 自动更新。

## 组成

| 组件 | 运行位置 | 作用 |
|---|---|---|
| `server/` | 宿主机 `0.0.0.0:5505` | 校验 `X-DNF-PVF-*` 签名，通过后反代到容器 gate `127.0.0.1:5506`；同时提供 `/pvf/manifest.json` 与 `/pvf/Script.pvf` |
| `client/` | 玩家 Windows 客户端 | 本地监听 `127.0.0.1:15505`，给发往服务端的请求签名；启动前比对 PVF 哈希并按 manifest 下载新 PVF；修改 `Config.toml` 的 `server_url` 后拉起 `dnf-launcher.exe` |

请求链路：

```text
dnf-launcher.exe
  -> 127.0.0.1:15505 (client guard, 计算 HMAC)
  -> 服务端 5505 (server guard, 校验 HMAC)
  -> 127.0.0.1:5506 (容器内 gate)
```

校验通过后，`X-DNF-PVF-HASH`、`X-DNF-PVF-TS`、`X-DNF-PVF-SIG` 会在反代前被删除，不会透传到 gate。

客户端启动时优先从同目录 `Config.toml` 的 `server_url` 读取服务端地址；读不到时必须显式传 `-upstream http://<服务端>:5505`，不会再回退到硬编码 IP。

## 构建

需要 Go 1.26+。

```bash
cd guard
openssl rand -hex 32 > hmac_secret   # 首次部署生成，服务端与客户端共用
./build.sh
```

已有部署请沿用现有的 `hmac_secret`（可从服务端 `pvf-guard/hmac_secret` 复制），否则所有旧客户端都需要重新分发。

产物：

- `bin/dnf-pvf-guard`：Linux 服务端
- `bin/dnf-pvf-guard.exe`：Windows 客户端

`build.sh` 会把 `hmac_secret` 通过 `-ldflags "-X main.hmacSecretHex=..."` 编进客户端；服务端则在启动时读取 `-secret-file`。也可以不落盘，直接用 `DNF_PVF_SECRET` 环境变量构建。

## 部署

目录示例（与当前线上一致）：

```text
/home/fy/ws/dnf-server/pvf-guard/
├── dnf-pvf-guard          # Linux 服务端
├── dnf-pvf-guard.exe      # 发给玩家的 Windows 客户端
├── hmac_secret            # 不要提交、不要外发
├── expected_sha256        # 当前客户端 PVF 的 SHA-256
├── client/Script.pvf      # 供客户端下载的 PVF 副本
├── sync_client_pvf.sh
└── dnf-pvf-guard.service
```

安装 systemd 服务：

```bash
sudo cp dnf-pvf-guard.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now dnf-pvf-guard
curl http://127.0.0.1:5505/healthz
```

端口要求：

- `5505` 对玩家开放（PVF guard）
- `5506` 只监听宿主机回环（容器 gate），不要直接暴露公网

## 更新 PVF 后

服务端 PVF 修改并重启容器后，同步 guard 的客户端副本：

```bash
SRC=/home/fy/ws/dnf-server/data/Script.pvf \
GUARD_DIR=/home/fy/ws/dnf-server/pvf-guard \
./sync_client_pvf.sh
```

脚本会复制 `Script.pvf`、重算 `expected_sha256` 并重启 `dnf-pvf-guard`。玩家下次启动客户端 guard 时会发现哈希不一致，自动下载新的 `Script.pvf`。

## 安全说明

- **`hmac_secret` 绝对不能提交到仓库**，也不要放进客户端安装包以外的公开位置。
- HMAC 密钥会被编进 Windows 客户端，理论上可从客户端二进制中提取；它的作用是阻止“没走 guard 的旧客户端/改包客户端”直接连 gate，不是强反作弊。
- 时间戳允许 ±300 秒偏差，签名头只用于 5505 入口，校验后即删除。
- 公网部署建议在 5505 前再加一层 TLS/反向代理，避免 PVF 下载和签名头明文传输。
- `expected_sha256` 是公开信息，可以提交；`client/Script.pvf` 体积很大，不要提交到 Git。
