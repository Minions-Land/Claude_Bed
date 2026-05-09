# iPhone ⇄ MacBook CLI Bridge — 设计方案

**日期:** 2026-05-10
**作者:** mjm（与 brainstorming partner 合作）
**状态:** v1 设计已定稿，待用户 review 后转 implementation plan

---

## 1. 目标与非目标

### 1.1 核心场景

躺在床上拿 iPhone 继续使用 Mac 上白天开着的 `claude` / `codex` CLI 会话。所有计算、文件操作、API 请求仍然发生在 Mac 上；iPhone 只是远程 UI。

### 1.2 范围（v1）

- iPhone 端：PWA（Safari → Add to Home Screen），不走原生 iOS 应用
- Mac 端：常驻 daemon + 菜单栏 helper，开机自启，菜单栏有主开关，状态持久化
- 网络：**仅局域网**，daemon 只监听 LAN，不接入任何云服务
- 鉴权：Bearer Token + 自签 TLS + fingerprint pin
- 会话模型：只做 **attach**。目标会话必须从 `bed` wrapper 启动（该 wrapper 内部套 tmux）。手机新建会话（spawn）不在 v1
- 交互形态：混合模式
  - **Chat 视图**（主力）：ChatGPT 风格全宽消息流，代码块 + 权限提示做结构化卡片
  - **Raw 视图**（兜底）：原始 PTY 字节流，完整 TUI
- 输入：iOS 系统键盘 + 内置 Dictation（语音按钮）+ Quick Actions 栏
- 断线重连：通过 tmux scrollback 补回历史

### 1.3 明确不做（v1 砍掉）

- 从手机新建会话 / spawn 新的 claude 进程
- 项目路径白名单、路径自由输入、最前窗口跟随
- Mac 剪贴板 → iPhone 桥接
- Face ID 二次解锁
- 敏感操作二次确认卡片
- 跨网访问（Tailscale / Cloudflare Tunnel）
- 附着到"已经在 iTerm 里跑着"的非 `bed` 启动的 claude 进程（POSIX 层面不可行）

### 1.4 关键已决策的"没选"

用户知悉 Anthropic 官方已有 `claude --remote-control` 功能（走 `wss://bridge.claudeusercontent.com` 云端中继）。**用户明确选择自建方案而非官方方案**，理由：数据不出家里局域网、自主可控。不要把"切回官方方案"作为"省事优化"重新提出来。

---

## 2. 系统拓扑

```
┌────────────────┐                         ┌──────────────────────────────────┐
│   iPhone       │                         │         MacBook                  │
│  Safari PWA    │ ◀─── WSS (LAN only) ──▶│                                  │
│  @ Home Screen │      HTTPS (static)     │  ┌────────────────────────────┐ │
│                │                         │  │ bridge-daemon (Go)         │ │
│                │                         │  │  HTTP/TLS + static server  │ │
│                │                         │  │  WS server (multiplex)     │ │
│                │                         │  │  tmux adapter              │ │
│                │                         │  │  pattern spotter           │ │
│                │                         │  │  pairing + auth            │ │
│                │                         │  └──────┬─────────────────────┘ │
│                │                         │         │ tmux -C control mode  │
│                │                         │         ▼                       │
│                │                         │  ┌────────────────────────────┐ │
│                │                         │  │ tmux server                │ │
│                │                         │  │  session: bedroom          │ │
│                │                         │  │   └─ claude (PTY)          │ │
│                │                         │  └────────────────────────────┘ │
│                │                         │                                  │
│                │                         │  ┌────────────────────────────┐ │
│                │                         │  │ menubar helper (Swift)     │ │
│                │                         │  │  ↔ daemon via Unix socket  │ │
│                │                         │  └────────────────────────────┘ │
└────────────────┘                         └──────────────────────────────────┘
```

### 2.1 Opt-in 可见性模型（关键设计决策）

用户默认用 `claude` 直接启动 → 会话在 iTerm 自己的 PTY 里 → daemon 完全看不见 → 手机上不存在这个会话。

用户用 `bed claude` 启动 → wrapper 把命令套进 tmux → daemon 能通过 tmux control mode 订阅到 → 手机可见。

**这是一个 per-invocation 的显式选择，不是一个全局开关。** 它同时提供两层价值：(a) 无认知负担的可见性切换；(b) 默认情况下敏感会话（Keychain 操作、`~/.ssh` 相关等）不在手机的可达范围内，哪怕 daemon 被攻破或 token 泄露。

---

## 3. 组件

### 3.1 `bed` wrapper

极小的 shell wrapper，位于 `scripts/bed`（bash 脚本，不是 Go 二进制 — 过度设计）。职责：

```
bed [-n name] <command> [args...]
```

实现：

- Session name 派生规则：
  - 若带 `-n name` → 用 `name`
  - 否则：`bed-$(basename $PWD)-<cmd>`（例 `bed-iphone-cli-bridge-claude`），把 cwd 和命令名都编进去避免"同目录跑 `bed claude` 和 `bed codex` 都叫 `bed-home`"的撞名问题
- 执行 `tmux new-session -As "$name" -- "$@"`
  - `-A` 附加到已存在的同名 session；`-s` 指定 session name
- 不依赖 daemon：你没装 daemon 也能单独用 `bed`，它就是一个方便的 tmux wrapper
- 首次启动前检测 tmux 是否存在，不存在则 `echo "bed requires tmux. brew install tmux"` 并退出

理由：用户（B 方案）偏好一个通用 wrapper 而非 `ccr` 这样命令特化的 alias，因为 `bed npm test`、`bed python script.py` 等后续都能无感进入手机可见范围。

### 3.2 `bridge-daemon`（`cmd/bridge-daemon`）

Go 单二进制。内部五个子系统，按职责严格分层，互不知道彼此的内部细节：

- **`internal/httpsrv`** — TLS 初始化（自签证书生成/读取）、静态文件服务（发 PWA 资产）、HTTP 路由
- **`internal/ws`** — WebSocket 升级、帧解析、按 `session_id` 路由到对应 adapter；不懂 tmux
- **`internal/tmux`** — tmux control mode 客户端。封装：list-sessions、capture-pane（回放）、pipe-pane（实时字节流）、send-keys、订阅 session-closed 事件；不懂 WS
- **`internal/tmux/spotter`** — 旁路订阅 PTY 字节流，识别代码块边界和权限提示，推独立 channel。不拦截字节流本身
- **`internal/auth`** — Bearer token 生成、Keychain 存取、HTTP/WS 中间件；不懂业务
- **`internal/pair`** — 配对 HTTP 端点 + QR JSON 序列化
- **`internal/state`** — `~/.config/iphone-cli-bridge/state.json` 读写（开关状态、端口、已配对设备清单）

### 3.3 菜单栏 helper（`menubar/`）

独立 Swift 二进制。职责：

- macOS status item + 下拉菜单
- 主开关（ON/OFF）
- 当前 daemon 状态、LAN 监听地址、活跃会话数
- 配对入口（弹出 QR code 展示窗口）
- 已配对设备列表 + 撤销
- 首选项、日志入口

通信：与 daemon 通过 Unix domain socket（`~/.config/iphone-cli-bridge/ctl.sock`）。daemon 挂了 menubar 变灰但不崩。

### 3.4 PWA（`pwa/`）

纯原生 HTML/CSS/JS，不用 React/Vue。使用 `xterm.js` 作为 raw 视图的终端模拟器。

三个页面（client 侧 router）：

- `#/pair` — 首次扫码配对
- `#/sessions` — 会话列表
- `#/s/<name>` — 单会话，顶部 segmented control 切 chat ↔ raw

Service Worker（`sw.js`）：缓存静态资源，实现 "Add to Home Screen" 后的 app-like 体验。不做后台 WS 保活（iOS 不允许）。

Token 存储：IndexedDB。配对时 pin 住服务端 cert fingerprint，后续连接时 PWA 自己校验。

---

## 4. WebSocket 协议

单个 WS 连接承载多个会话的双向流。帧为 JSON（后续可以升级为 msgpack，不影响协议语义）。

### 4.1 Client → Server

```json
{ "t": "auth",    "token": "<bearer>" }
{ "t": "list" }
{ "t": "attach", "session": "bedroom", "view": "chat" }
{ "t": "keys",   "session": "bedroom", "data": "ls\r" }
{ "t": "resize", "session": "bedroom", "cols": 80, "rows": 24 }
{ "t": "detach", "session": "bedroom" }
```

### 4.2 Server → Client

```json
{ "t": "hello",    "daemon_version": "0.1.0" }
{ "t": "sessions", "list": [{"name":"bedroom","active":true,"last_active":1778...}] }
{ "t": "stream",   "session": "bedroom", "bytes": "<base64 PTY bytes>" }
{ "t": "signal",   "session": "bedroom", "kind": "code_block",
                   "meta": {"lang":"python","range":[1234,5678]} }
{ "t": "signal",   "session": "bedroom", "kind": "permission",
                   "meta": {"prompt":"Allow Bash(pytest ...)", "options":["yes","no"]} }
{ "t": "closed",   "session": "bedroom", "reason": "killed_externally" }
{ "t": "error",    "code": "unauth|no_session|internal", "detail": "..." }
```

`stream` 是主字节流，raw 视图直接喂给 xterm.js。`signal` 是 spotter 的旁路信号，chat 视图用来渲染结构化卡片（代码块、权限提示）。两个通道参考的是同一个字节流，所以一致性是保证的。

---

## 5. 配对与安全

### 5.1 配对流程

1. 用户点菜单栏 → "Pair new device"
2. menubar 向 daemon 请求生成一次性 nonce（120s 有效）
3. daemon 返回 QR 内容：
   ```json
   {
     "host": "192.168.1.42",
     "port": 7823,
     "nonce": "<one-time>",
     "fp": "<sha256 of server cert, 仅供用户比对>"
   }
   ```
4. iPhone Safari 打开 PWA → 点 Pair → 使用 camera API 扫码
5. 首次连接时 Safari 会显示"此站点不受信任"，展示一个证书详情页；QR 里同时显示 `fp` 的前 6 位 short-code，用户可以**肉眼比对** Safari 详情页里的 fingerprint 前缀是否一致，作为反中间人的防线；一致后点"访问此网站"
6. PWA 发 `POST https://<host>:<port>/pair { nonce, device_name }`
7. daemon 校验 nonce → 生成永久 bearer token → 返回
8. PWA 存 token 到 IndexedDB；之后所有请求带 `Authorization: Bearer <token>`

**关于证书 pin：** 浏览器 JS 无法直接读取 TLS cert（不像 iOS 原生 app 可以做 certificate pinning）。所以 v1 的 cert 验证靠 Safari 自身的证书存储：用户第一次点"访问此网站"后，Safari 把该 cert 加入例外名单，之后静默通过；如果 cert 变了（比如 daemon 被攻击者替换），Safari 会再次弹警告提示不匹配。`fp` 字段的作用是让用户**有能力肉眼比对**，而不是让 PWA 自动 pin。这个边界是 PWA 方案的固有限制，接受之。

### 5.2 TLS 证书

**方案：self-signed cert + Safari 证书例外**。

- daemon 首次启动时生成自签 cert（CN = `bridge.local`，SAN 包含 `bridge.local` 和所有非 loopback IPv4）
- cert + private key 存在 `~/.config/iphone-cli-bridge/`，权限 0600
- 用户首次打开 Safari 会有一次"不受信任"警告，对照 QR 中 `fp` 前缀肉眼比对后点"访问此网站"，Safari 即加入例外，后续无警告

砍掉 mkcert + CA profile 的原因：PWA 场景下"Safari 例外 + 用户肉眼比对 fp"这套人工流程对单人自用够用，装 profile 的额外步骤不值得。注意 v1 没有浏览器层的 cert pinning，完全依赖 Safari 的证书存储；这是 PWA 固有约束。

### 5.3 Token 管理

- 使用 macOS Keychain 存储所有设备的 bearer token（服务名 `com.mjm.iphone-cli-bridge`）
- menubar "Manage devices" 展示已配对设备 + 最后使用时间 + 撤销按钮
- 撤销 = 从 Keychain 删除对应 token

### 5.4 网络层边界

- daemon 只监听 `0.0.0.0:<port>`（LAN），**不做任何内网穿透**
- 不绑定 `127.0.0.1-only` 因为 iPhone 要能连进来
- macOS 的 `Network` framework 或 `net.Listen` 直接绑即可
- v1 不处理"只允许特定 IP 段"的防火墙规则，信任 LAN

---

## 6. 会话持久化与断线重连

### 6.1 "Ring buffer" = tmux scrollback

不自己实现 ring buffer。tmux 默认 2000 行 scrollback（可改到更大，配置建议 10000）。

断线重连流程：

1. PWA 检测 WS 断开 → 尝试重连（指数退避，1s / 2s / 5s / 10s / 30s）
2. 重连成功 → `auth` → 重新 `attach` 之前的 session
3. daemon 回复 `attach_ok`，**先发送一轮 `stream` 帧回放**（从 `tmux capture-pane -p -S -3000`），然后切到实时流
4. PWA 对 raw 视图：把回放喂给 xterm.js；对 chat 视图：spotter 也会对回放内容跑一遍，信号用 `replay: true` 标记

### 6.2 Session 外部被 kill

- daemon 订阅 tmux control 通道的 `%session-closed` 事件
- 收到后推 `{"t":"closed","session":...}` 给所有 attach 在该 session 的 client
- PWA 弹"会话已结束"，回到会话列表

---

## 7. UI 行为细节

### 7.1 Chat 视图（ChatGPT 风格，非气泡）

**注意：** brainstorming 阶段浏览器里画的中间版本 mockup 用的是 iMessage 气泡风格（用户消息靠右气泡），最终决议选的是 B 方案（ChatGPT 风格），因此实施时以本节为准、以那张 mockup 为过时参考。

- 用户消息：浅色背景块，左对齐，前缀 "You"，**不靠右、不用气泡**
- Claude 消息：无背景，全宽 markdown 排版（代码块、列表、标题都有呼吸空间）
- 代码块：从 spotter `code_block` 信号渲染；带语言标签 + 复制按钮 + syntax highlight（`highlight.js` 或 `prism.js`）
- 权限提示：从 spotter `permission` 信号渲染成底部卡片，两个按钮（允许/拒绝）。spotter 在识别 permission 提示时同时记录当前 claude TUI 的选项布局（方向键菜单或数字列表），PWA 点击"允许"/"拒绝"时，daemon 根据记录的布局构造正确的键序（例如 `\r`、`↓\r`、`"1"+\r`）发回 tmux。**实现阶段需要先做一次 claude/codex 权限 UI 摸底，把已知的几种布局写死到 spotter**；未识别的布局由 chat 视图 fallback 显示"切到 raw 视图操作"。
- 流式：PTY 字节流里的"助手正在输出"阶段用打字机效果追加到当前消息

### 7.2 Raw 视图

- 全屏 xterm.js，黑底
- 底部功能键栏解决 iPhone 键盘缺少 Esc/Tab/方向键/Ctrl 的问题
- **Ctrl chord 模式**：点"⎈" → 下一个字母键变 Ctrl-X
- 退出 chord 模式：再点一次"⎈"或 3 秒无输入自动退出

### 7.3 Quick Actions 栏

- 输入框上方横向滚动条，默认: `continue` / `yes` / `no` / `Esc` / `/compact`
- 用户可在首选项里编辑（v1 硬编码，v2 加编辑 UI）
- 每个按钮等价于发 `keys` 帧，内容可配置

### 7.4 语音按钮

- 输入框右侧话筒图标 → 调用 Web Speech API（`SpeechRecognition`，iOS Safari 16+）
- 转写结果填入输入框，用户可编辑后发送
- 失败（权限拒绝 / 不支持）时静默 fallback 到 iOS 系统 Dictation（键盘上的麦克风）

---

## 8. 边界情况清单

| # | 情况 | 处理 |
|---|---|---|
| 1 | Mac 换 Wi-Fi IP 变了 | daemon mDNS 广播 `bridge.local`；PWA 先解析 `bridge.local` 失败再 fallback 到配对存的 IP |
| 2 | iPhone 熄屏 30s+ WS 被 kill | 重连时 `capture-pane -S -3000` 拉历史 |
| 3 | tmux session 被外部 kill | daemon 订阅 session-closed 事件推 `closed` 帧，PWA 回列表 |
| 4 | Wi-Fi 未连时 daemon 启动 | 订阅 macOS 网卡事件，up 时重广播 mDNS |
| 5 | 多 iPhone 同连一个 session | v1 接受并发控制（都能发按键，互相看得到）；v2 加"控制者"锁 |
| 6 | claude 发非标准 ANSI 序列 | xterm.js 兜底主流序列；chat 视图抽风时用户切 raw 视图 |
| 7 | daemon 进程崩溃 | Launch Agent `KeepAlive` 自动重启；tmux 会话不受影响 |
| 8 | Keychain 访问被拒 | 首次访问弹系统授权框；拒绝后 fallback 到 `~/.config/iphone-cli-bridge/tokens.enc`（用 daemon 启动时从环境或首次生成的对称 key 加密），menubar 提示"Keychain 已关闭，降级到文件存储"；用户可以之后打开 Keychain 访问权限后再切回 |
| 9 | Safari 清缓存 / IndexedDB 被 iOS 回收 | PWA 侧 token 丢失时重新引导用户扫码配对；daemon 侧原 token 记录不影响别的设备 |
| 10 | PWA 退出 Safari 一段时间后再打开，cert 对应的 Safari 例外可能被清理 | 用户会再次看到"不受信任"警告，依旧按首次配对的流程肉眼比对 fp 后点"访问" |

---

## 9. 持久化状态

`~/.config/iphone-cli-bridge/state.json`：

```json
{
  "enabled": true,
  "port": 7823,
  "auto_start": true,
  "paired_devices": [
    {"id":"...","name":"mjm's iPhone","paired_at":1778...,"last_seen":1778...}
  ],
  "quick_actions": ["continue","yes","no","Esc","/compact"]
}
```

Token 单独存 Keychain，不写这个文件。

Launch Agent plist（`~/Library/LaunchAgents/com.mjm.iphone-cli-bridge.plist`）：
- `KeepAlive: true`（崩溃自动重启）
- `RunAtLoad: true`（登录自启）
- `ProgramArguments` 指向 `bridge-daemon` 二进制

**关键行为**：daemon 启动时读 `state.json`。若 `enabled == false`，进程正常启动但不开端口监听，菜单栏显示"off"状态；用户拨开关后再 listen。这保证用户的"关掉"设置在重启后仍生效。

---

## 10. 部署流程（用户视角）

一次性：

```sh
git clone <repo> && cd iphone-cli-bridge
./scripts/install.sh
  # 编译 daemon + menubar + bed
  # 装 Launch Agent
  # 把 bed 加到 PATH
  # 启动 menubar，引导首次配对
```

然后点菜单栏 → Pair → iPhone Safari 打开 `https://bridge.local:7823` → 扫码 → 完成。

日常：

```sh
bed claude            # 以后想让手机看到的会话用 bed 启动
# 不想被手机看到的敏感会话照常用 claude
```

---

## 11. 技术栈确认

- **Go** — daemon、bed wrapper
- **Swift** — menubar helper（macOS 原生）
- **原生 HTML/CSS/JS + xterm.js** — PWA
- **tmux** — 会话容器（用户需预装，macOS 默认没有，`install.sh` 应检测并提示 `brew install tmux`）

依赖的 Go 库：
- `github.com/gorilla/websocket` — WS server
- `github.com/skip2/go-qrcode` — 生成 QR
- `github.com/keybase/go-keychain` — Keychain 存取
- `github.com/grandcat/zeroconf` — mDNS 广播

---

## 12. 实施切片建议（供写 implementation plan 参考）

1. **骨架跑通**：`bed` wrapper + 最小 daemon（HTTP static + 裸 WS echo）+ 最小 PWA（连上能收到 echo）
2. **tmux 集成**：tmux adapter → 能从 PWA 看到 `tmux ls` 的结果，能 attach 一个 session 看到字节流
3. **Raw 视图**：xterm.js 渲染 + 功能键栏 + Ctrl chord
4. **认证与配对**：TLS 自签、pairing 端点、QR 生成、menubar 触发配对、token 存 Keychain
5. **Chat 视图基础版**：ChatGPT 风格流式，不带 spotter（先让 PTY 去 ANSI 直接喂 markdown）
6. **Pattern Spotter**：代码块识别 → 卡片；权限提示识别 → 卡片
7. **断线重连**：指数退避 + scrollback 回放
8. **Launch Agent + mDNS + 网卡事件**
9. **菜单栏完善**：设备管理、日志入口、首选项
10. **Service Worker + Add to Home Screen 打磨**

每个切片都能独立验证，不会卡在整合地狱。
