# Claude Bed

> 躺在床上也能 vibe-coding。iPhone 接管 Mac 上正在跑的 `claude` / `codex` / 任何命令行，全程不出家里局域网。

一个 Mac 上的 Go daemon + iPhone 上的 PWA，让你在同一个 Wi-Fi 下从手机接管 Mac 终端里正在跑的会话——原始 TUI 和聊天视图任选。设计目标不是"重做 Anthropic 官方 `claude --remote-control`"，而是**数据路径全部留在局域网**：你的代码、上下文、token 不会经任何第三方中继。

![Architecture](docs/architecture.png)

## 这是什么

Mac 上跑一个 `bridge-daemon`（Go 单二进制，约 9 MB）。启动后：

- 监听 `https://0.0.0.0:7823`（仅局域网，自签证书）
- 把 PWA 的静态文件（`pwa/`）直接当 web 服务器发出去
- 提供一个 WebSocket endpoint（`/ws`）承载所有双向流
- 在你用 `bed <命令>` 启动的 tmux 会话上做 attach，把 PTY 字节流桥到 WebSocket

iPhone 上 Safari 打开 `https://<mac-ip>:7823/`，扫码配对一次，之后 Add-to-Home-Screen 像原生 app 一样用。

**关键：只有从 `bed` 启动的命令手机才看得到**。你直接敲 `claude` 启动的会话照常在本地、daemon 看不见、手机上也看不见。这是一层天然的、零认知负担的可见性控制。

## Why not `claude --remote-control`?

Anthropic 官方已经有 `claude --remote-control` 能让 iPhone 从 `claude.ai` 接管 Mac 会话，走 `wss://bridge.claudeusercontent.com` 云端中继。如果你不在意数据走官方云、不需要桥接 codex / 其他命令行、不想自己维护一个 daemon——直接用官方功能即可，不用这个项目。

这个项目的存在理由：

- 数据不离开家里的 Wi-Fi
- 一套机制桥接 claude、codex、以及任何基于 PTY 的命令行（`bed npm test`、`bed python foo.py` 都行）
- 自主可控，可以按自己节奏加"权限按钮卡片""代码块高亮""菜单栏"等体验改进

## Features（v1）

- ✅ iPhone PWA（Safari → Add to Home Screen），零 App Store、零签名、零每周重装
- ✅ **Opt-in 可见性**：只有 `bed <cmd>` 启动的会话才会出现在手机上
- ✅ **Chat 视图**（文本流）+ **Raw 视图**（完整 TUI via `xterm.js`），一键切换
- ✅ **Quick Actions 栏**（continue / yes / no / Esc / `/compact`）
- ✅ **语音输入**（Web Speech API）
- ✅ **Raw 视图功能键**：Esc / Tab / 方向键 / `⎈` chord（按一下之后下一个字母变 Ctrl-X）
- ✅ **断线重连**：指数退避 + tmux scrollback 回放，熄屏/走开/Wi-Fi 抖动都能续上
- ✅ **Bearer Token + 一次性 nonce 配对**，自签 TLS
- ✅ **仅局域网监听**，不经任何公网

计划中（issues 欢迎）：

- Phase 2 —— Chat 视图 markdown + 代码块 syntax highlighting
- Phase 3 —— Pattern spotter：识别 claude 的权限弹窗，渲染为底部"允许/拒绝"卡片
- Phase 5 —— Launch Agent 开机自启、菜单栏 helper、mDNS (`bridge.local`)、Service Worker、`install.sh` 一键安装

## Quick Start

### 先决条件

- macOS（开发在 Apple Silicon，Intel 应该也能工作）
- tmux（`brew install tmux`）
- Go 1.22+（构建时用）
- iPhone，与 Mac 在同一 Wi-Fi

### 构建

```bash
git clone https://github.com/Minions-Land/Claude_Bed.git
cd Claude_Bed
./scripts/build.sh
```

或者手动：

```bash
# 如果 proxy.golang.org 连不上，用国内镜像
export GOPROXY=https://goproxy.cn,direct
go build -o bin/bridge-daemon ./cmd/bridge-daemon
```

### 第一次使用

```bash
# 终端 A：启动 daemon
./bin/bridge-daemon
# 记下它打印的 fingerprint 前 12 位，和 LAN IP（例如 192.168.1.42）

# 终端 B：启动一个你想让手机看到的会话
./scripts/bed claude
# （或 bed codex / bed npm test / 任何命令）
```

在 iPhone 上（同一 Wi-Fi）：

1. Safari 打开 `https://<LAN-IP>:7823/`（不是 http）
2. Safari 会报"此连接不是专用连接" → 点 **显示详细信息** → **访问此网站**
3. PWA 加载，进入 Pair 页
4. 回 Mac 第三个终端：
   ```bash
   curl -sk https://localhost:7823/pair/json
   ```
   把输出的 JSON 复制出来。**验证** JSON 里的 `fp` 前 12 字符和 daemon 打印的一致。
5. 粘贴 JSON 到 iPhone PWA 的 Pair 输入框，点 **Pair**
6. 会看到 `bed-<project>-claude` 这样的会话 → 点进去
7. 默认是 chat 视图，顶部切换 chat/raw
8. Safari → 分享 → **添加到主屏幕**，从此像 app 一样启动

### 日常使用

想让手机看到的会话，套 `bed`：

```bash
bed claude
bed codex
bed -n my-session python server.py
```

不想让手机看到的，直接跑：

```bash
claude
```

`bed` 就是一个 bash wrapper，本质是 `tmux new-session -A -s bed-<name> -- <cmd>`。你 Mac 上照常用 iTerm/Terminal，关窗口会话不会死（tmux detach 默认行为）；第二天躺床上从手机接回去。

## Architecture

### 系统拓扑

```
iPhone Safari PWA              LAN              Mac
───────────────────   ◀───── WSS ─────▶  ───
                                               ├─ bridge-daemon (Go)
  ┌──────────────┐       ① TLS 握手            │    │
  │ Pair 页      │───────② /pair（nonce→token）│    │─▶ 每 attach 一个 session，
  │ Session 列表 │       ③ WSS /ws            │    │   起一个 tmux -C attach-session
  │ Session 页   │       ④ attach <name>       │    │   子进程，读它的 stdout
  │  ├─ chat    │       ⑤ stream（base64）   │    │
  │  └─ raw     │       ⑥ keys → send-keys   │    │
  └──────────────┘                              │    ▼
                                                │  tmux server
                                                │    └─ bed-project-claude
                                                │          └─ claude (PTY)
                                                │
                                                └─ `bed`（bash wrapper）
                                                   把命令塞进 tmux
```

### 模块边界

| 模块 | 职责 | 不做什么 |
|---|---|---|
| `internal/state` | `state.json` 读写 | 业务逻辑 |
| `internal/certs` | 自签证书生成 / fingerprint | 网络 |
| `internal/auth` | Bearer token 发放 / 验证 | HTTP 细节 |
| `internal/pair` | `/pair` 端点 + nonce TTL | 验 token（那是 auth 的事） |
| `internal/tmuxctl` | tmux 控制模式客户端 | WebSocket |
| `internal/ws` | WS 升级 + 帧协议 + 路由 | tmux 内部 |
| `cmd/bridge-daemon` | 组装 + 启动 | 实现细节散到各子包 |
| `scripts/bed` | shell wrapper | 不依赖 daemon |
| `pwa/` | 静态 HTML/CSS/JS + xterm.js | 编译步骤 |

### WebSocket 帧协议

Client → Server:

```json
{ "t": "auth",    "token": "..." }
{ "t": "list" }
{ "t": "attach", "session": "bedroom", "view": "chat" }
{ "t": "keys",   "session": "bedroom", "data": "ls\r" }
{ "t": "resize", "session": "bedroom", "cols": 80, "rows": 24 }
{ "t": "detach", "session": "bedroom" }
```

Server → Client:

```json
{ "t": "hello",    "daemon_version": "0.1.0" }
{ "t": "sessions", "list": ["bed-foo", "bed-bar"] }
{ "t": "stream",   "session": "bed-foo", "bytes": "<base64>", "replay": true }
{ "t": "signal",   "session": "bed-foo", "kind": "permission", "meta": {...} }
{ "t": "closed",   "session": "bed-foo", "reason": "killed_externally" }
{ "t": "error",    "code": "unauth|no_session|..." }
```

## Configuration

所有可调状态存在 `~/.config/iphone-cli-bridge/`：

```
state.json       # 端口、Quick Actions、偏好
cert.pem         # 自签证书（首次启动自动生成）
key.pem          # 对应私钥（0600）
```

`state.json` 示例：

```json
{
  "enabled": true,
  "port": 7823,
  "auto_start": true,
  "paired_devices": [
    {"id": "abc123", "name": "iPhone", "paired_at": 1778342645}
  ],
  "quick_actions": ["continue", "yes", "no", "Esc", "/compact"]
}
```

改端口：改 `port` 字段，重启 daemon。

**撤销设备**（v1 只能手动）：从 `state.json` 的 `paired_devices` 删掉对应条目，重启 daemon；token 本身在 daemon 内存里 issue，重启即全部失效，手机重新配对即可。

## Troubleshooting

**iPhone Safari 一直"此连接不是专用连接"**
第一次访问正常。点"显示详细信息"→"访问此网站"。Safari 会记住这个例外。如果你清了 Safari 历史，需要再走一次。

**配对点 Pair 一直转圈或报错**
多半是 Safari 还没接受证书例外。先在 Safari 里直接访问 `https://<IP>:<port>/`（不是 PWA 里的 fetch），走一次信任流程，再回 PWA 点 Pair。

**手机看不到会话**
检查：
1. 会话是从 `bed` 启动的吗？直接 `claude` 不会出现
2. `tmux ls` 能看到 `bed-*` 前缀的 session 吗？
3. daemon 和手机同一个 Wi-Fi 吗？

**我换了 Wi-Fi 后连不上**
现在 IP 变了，配对时存的 IP 失效。v1 需要重新配对。Phase 5 会加 mDNS (`bridge.local`) 自动处理。

**claude 权限弹窗没反应**
v1 的 chat 视图没识别权限弹窗（Phase 3 才做）。临时解法：切到 **raw** 视图，用数字键或方向键回答。

## Development

### 测试

```bash
go test ./...              # 全部单元测试 + tmux 集成测试
go test ./internal/ws/...  # 只测某个包
```

### 调试 WebSocket

```bash
./bin/wsprobe -t <TOKEN> -s <SESSION> -n 10
```

一个极简 WS 客户端，会 attach 一个 session 并打印前 N 个帧。用于调 daemon 端问题而不牵扯 PWA。

### 目录结构

```
├── cmd/
│   ├── bridge-daemon/           主 daemon
│   └── wsprobe/                 调试用 WS 客户端
├── internal/
│   ├── auth/                    token 注册表
│   ├── certs/                   自签证书生成
│   ├── pair/                    /pair 端点 + nonce
│   ├── state/                   state.json R/W
│   ├── tmuxctl/                 tmux -C 客户端
│   └── ws/                      WebSocket 帧 + 路由
├── pwa/                         静态资产（daemon 发出去）
│   ├── index.html
│   ├── app.js                   路由
│   ├── pair.js                  配对页
│   ├── ws-client.js             WS 连接 + 重连
│   ├── terminal.js              Chat + Raw 视图
│   ├── style.css
│   └── vendor/xterm.min.*       xterm.js 5.3.0
├── scripts/
│   ├── bed                      shell wrapper
│   ├── build.sh                 构建脚本
│   └── run.sh                   便利启动脚本
├── docs/
│   └── superpowers/
│       ├── specs/               设计文档
│       └── plans/               实施计划（Phase 1-5）
└── go.mod
```

## Security Notes

- 传输全部 TLS，但用的是**自签证书**。Safari 层面通过用户一次性信任来接受；PWA 无法做浏览器级 pinning（iOS 限制）。首次配对时**肉眼比对 QR 里的 fp 和 daemon 打印的 fingerprint 前 12 位**就是你唯一的反中间人检查。
- Token 存在 daemon 进程内存 + PWA 的 `localStorage`。v1 不持久化 token，daemon 重启=设备需要重配。Phase 5 会加 Keychain 存储。
- **仅局域网**监听。不做任何公网穿透。你在咖啡厅 Wi-Fi 用这个要自己判断网络可信度。
- 想彻底关掉：直接 kill daemon 进程即可，tmux 会话不受影响。

## License

MIT（见 `LICENSE`）

## Acknowledgments

- 思路启发自 Anthropic 官方的 `claude --remote-control`
- `xterm.js` 负责 raw 视图的终端仿真
- `tmux` 是整个架构的基础——没有 control mode 这事做不成
