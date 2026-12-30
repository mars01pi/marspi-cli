# Marspi CLI

[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go)](https://go.dev)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue)](LICENSE)
[![Bubble Tea](https://img.shields.io/badge/TUI-Bubble%20Tea-ff69b4)](https://github.com/charmbracelet/bubbletea)

> Go 实现的终端 AI 编程助手 — 零第三方依赖核心，Bubble Tea TUI 交互

---

## ✨ 特性

| 特性 | 说明 |
|------|------|
| 🖥 **TUI 交互** | Bubble Tea 多行输入、可滚动历史、分区着色、任务可中断（`Esc`） |
| 🧠 **三级上下文压缩** | micro → session → full compact，自动管理 token 上限 |
| 🧭 **Smart Routing** | 关键词 + LLM 混合评分，自动在 low / medium / high 三级模型间路由 |
| 🔄 **Loop Engineering** | `/loop <goal>` 三智能体协作循环 |
| 🛠 **DevFlow** | `/df <goal>` 可配置 Design→…→Push 流水线（Spec / `--workflow`） |
| 🔌 **Flash-ext 代理** | OpenAI 兼容 HTTP 服务，自动注入结构化思考框架 |
| 💾 **长期记忆** | `search_memory` / `append_memory` 跨会话持久化 |
| 📦 **技能系统** | SKILL.md 技能加载，`use_skill` 按需调用 |
| 🛠 **12 个内置工具** | read / write / edit / search / grep / bash / web_search / view_image … |
| 🔒 **安全防护** | 危险命令检测 + 路径越界校验 + 目录输出过滤 |

---

## 🚀 快速开始

```bash
# 1. 构建
make build

# 2. 配置
export MARS_KEY=sk-your-key
export MARS_API_URL=https://api.deepseek.com
export MARS_MODEL=deepseek-v4-flash

# 交互模式的工具权限，可选 legacy / read-only / workspace-write / full-access
export MARS_PERMISSION=workspace-write

# 3. 启动交互模式（默认 TUI）
./marspi-cli

# 环境诊断
./marspi-cli -doctor

# 会话管理
./marspi-cli session list
./marspi-cli session list --json
./marspi-cli session new
./marspi-cli resume <session-id>
./marspi-cli resume --last
./marspi-cli resume   # 交互选择历史会话
# 也可以使用全局参数恢复会话
./marspi-cli --session <session-id>

# Flash-ext 代理模式
./marspi-cli flash-ext --port 8080
```

> 💡 设置 `MARS_PLAIN=1` 退回旧版单行 REPL（用于管道/非 TTY 场景）

## 中断与退出

| 场景 | 按下 `Ctrl+C` 后的行为 |
|------|-----------------------|
| TUI 正在执行任务或等待审批 | 取消当前任务，保留会话，可以继续提问 |
| TUI 空闲 | 正常退出，返回 `0` |
| Plain 等待输入、审批或执行任务 | 取消并退出，返回 `130` |
| `run` 等待管道输入或执行任务 | 取消并退出，返回 `130`。读取输入时取消不会生成 JSON 或 JSONL 事件 |

交互模式和 `run` 收到进程信号 `SIGINT` 或 `SIGTERM` 时会取消本次命令。交互模式退出前会释放会话锁。中断审批不会批准操作。强制终止（如 `SIGKILL`）可能留下锁文件。

Go 调用方可以使用 `cmd.ExecuteContext(ctx, cfg, args, stdin, stdout, stderr)`。调用方设置的截止时间覆盖读取输入的阶段，超时返回 `124`。CLI 不关闭调用方的输入流。Linux 和 macOS 的终端与系统管道支持中断读取。对于自定义阻塞式 `io.Reader`，取消后底层的一次 `Read` 可能仍在等待，调用方应在复用前让它返回。

---

## 单次执行与管道输入

```bash
./marspi-cli run "说明这个项目的启动流程"
git diff | ./marspi-cli run --json "审查变更，指出可能的回归"
./marspi-cli run --stream-json --timeout 2m "找出会话保存的位置"
printf '概括 README.md' | ./marspi-cli run
```

`run` 将整个标准输入作为一次任务处理，最后一行无需换行。若同时提供提示词和管道输入，两者以一个空行分隔，提示词在前。`/new`、`/df` 等斜杠命令会作为普通文本交给模型。

| 格式 | 标准输出 |
|------|----------|
| 默认 | 成功时输出最终回答 |
| `--json` | 一个 JSON 对象，含 `session_id`、`run_id`、`status` 和 `usage`，有回答时含 `content`，执行失败时含 `error` |
| `--stream-json` | 每行一个 JSON 事件，从 `run.started` 开始，以 `run.completed`、`run.failed`、`run.timeout` 或 `run.canceled` 结束 |

两个 JSON 选项互斥。流式消费时按 `message_id` 拼接 `message.delta` 的 `delta` 增量。模型未返回增量时可直接取结束事件的 `content`。工具调用按 `tool_call_id` 关联，单次工具失败后模型仍可继续回答。需要判定工具是否成功时，请检查 `tool.completed` 的 `status`。事件中省略模型推理字段和原始工具参数。

诊断信息写入标准错误。退出码为 `0` 成功、`1` 执行失败、`2` 参数或配置错误、`124` 超时、`130` 用户中断。`--timeout` 从读完输入后开始计时，默认 `0` 表示不额外限制任务时间。参数或配置检查失败时不会启动任务，也不会输出任务事件。

**访问范围** — 每次运行使用临时会话，不加载或保存交互历史，事件 ID 仅用于关联本次运行。只注册 `read`、`grep`、`search`、`view_image` 和 `attempt_completion`，不启动 MCP，也不提供 Shell 或写入工具。文件工具通过 Go 的 `os.Root` 限制在启动目录内。该目录中的敏感文件仍可能被读取并发送给模型，请在可信项目中运行，处理不可信输入时使用隔离的工作目录。

---

## 写入前检查文件差异

使用 `./marspi-cli --permission workspace-write` 启动交互会话。模型调用 `write` 或 `edit` 时，先检查目标路径和变更范围，再决定是否执行。预览按当前文件计算，`@@` 标示修改位置，`-` 表示删除，`+` 表示新增。多处替换会显示实际受影响的代码。

```diff
@@ -1,2 +1,2 @@
-debug=true
+debug=false
 port=8080
```

- 在 TUI 中用 `↑` / `↓` 或滚轮滚动，`PgUp` / `PgDn` 翻页，`Home` / `End` 跳到首尾。`Y` 批准，`N` 或 `Esc` 拒绝，`Ctrl+C` 取消当前任务。空 `Enter` 不会批准。Plain 在差异下方等待 `y` 或 `n`。
- 等待审批期间，目标文件被替换、内容变化或新建文件的目标已存在时，本次操作会失败，需要重新检查。复核与写入之间没有跨进程文件锁。
- 最多预览 200 行，每行最多 500 个显示列。任一版本超过 256 KiB 或检测到二进制内容时只展示摘要。**批准会应用完整修改**，包括未显示的部分。
- 差异仅在本地审批时展示。TUI 收起后只保留审批标题，Plain 的终端回滚区可能保留预览。工具调用本身的参数和执行结果沿用原有的会话保存规则。
- `legacy` 仍只对 `edit` 请求文件审批，`write` 直接执行。`read-only` 拒绝写入，`full-access` 直接执行项目内写入。非交互的 `run` 不显示差异或等待审批。

---

## 工具执行结果

交互模式下，`bash` 工具会在合并的标准输出和标准错误前写入实际退出码，例如 `exit code: 7`。退出码为零表示命令成功。非零退出码表示本次命令失败，模型仍能查看输出并继续处理任务。超时或取消时会保留已经收到的输出，命令未启动或被信号终止时不会虚构退出码。

工具结束事件使用以下状态。它们描述单次工具调用，整次任务的状态由任务结束事件给出。

| 状态 | 含义 |
|------|------|
| `completed` | 工具执行成功 |
| `failed` | 工具执行失败，包括命令返回非零退出码 |
| `timeout` | Shell 超时或任务达到截止时间 |
| `canceled` | 执行或等待确认期间任务被取消 |
| `denied` | 用户拒绝执行 |

`run` 仍只提供只读工具，不开放 Shell。上述 Shell 退出码与 `marspi-cli run` 自身的进程退出码相互独立。

---

## ⌨️ TUI 快捷键

首页显示项目路径和常用操作。顶部显示项目名、模型或路由模式，以及本次会话实际使用的权限模式。窗口较窄时会优先保留权限和操作提示。输入框随换行增高，最多显示六行，长文本跟随光标滚动。

| 按键 | 作用 |
|------|------|
| `/` | 空闲时在输入框开头列出内置命令，继续输入可按命令名或别名筛选 |
| `@` | 在普通任务的行首或空白后输入，按文件名或相对路径搜索项目文件 |
| `↑` / `↓` | 在候选命令或文件间切换 |
| `Tab` | 补全命令，或选中文件并填入引用标记 |
| `Enter` | 提交输入框中的实际文本，即使候选列表仍然可见 |
| `Shift+Enter` / `Ctrl+J` | 换行（Cursor/VS Code 终端下 Shift+Enter 发 `\n`） |
| `Alt+Enter` | 换行（备用） |
| `PgUp` / `PgDn` | 滚动历史（滚轮亦可） |
| `Ctrl+O` | 切换所有工具的结果预览，再按一次恢复默认显示 |
| `Ctrl+B` | 展开或收起最近一段已完成的思考记录 |
| `Esc` | 收起候选并保留输入，审批时拒绝操作，执行任务时中断 |
| `/stop` / `/s` | 中断当前任务 |
| `Ctrl+C` | 空闲时退出，执行或等待审批时取消当前任务 |

例如输入 `/he`，按 `Tab` 填入 `/help`，再按 `Enter` 查看帮助。输入 `/l` 时，可用 `↓` 选中 `/loopg`，按 `Tab` 后继续输入目标。命令补全只在 TUI 空闲、光标位于单行命令末尾时出现。输入参数后自动收起。

工具完成后会在原位置显示状态。成功时默认折叠结果，失败时默认显示前三行。按 `Ctrl+O` 只会展开工具事件已有的预览。CLI 不会重新执行工具或再次读取文件。审批差异仍只在审批面板中显示。

流式和非流式回答均支持 Markdown 标题、无序列表、引用、粗体、行内代码和围栏代码块。代码块保留缩进与字面标记。调整窗口大小时，历史消息和代码长行会重新换行。

### 用 `@` 引用项目文件

在输入末尾键入 `请对比 @main`，用 `↑` / `↓` 确认相对路径，按 `Tab` 选中文件。接着输入 `和 @internal/` 可以再选一个。含空格的路径会自动加引号，例如 `@"docs/开发 指南.md"`。状态栏显示已选文件数，删除对应标记即可取消引用。

- 只有按 `Tab` 选中且仍保留完整标记的文件，才会在按 `Enter` 时读取并发送给本次任务使用的模型。输入或粘贴的 `@` 文本、邮箱地址、斜杠命令参数、Plain 和 `run` 输入都不会自动附加文件。
- 搜索范围为启动目录及其子目录。Git 项目包含已跟踪的文件和未被忽略的新文件。隐藏路径、常见凭据文件名、依赖和构建目录、符号链接会被过滤。文件名过滤无法识别正文里的敏感信息，请在发送前确认内容可分享。
- 仅支持 UTF-8 文本，每次最多 5 个不同文件，每个最多 32 KiB，合计最多 64 KiB。提交时会重新校验。文件失效或超限会停止本次请求并显示错误。
- 会话保留输入的路径标记，附件正文只提供给本次任务。模型回答中引用的内容会随回答正常保存。

---

## 🔧 环境变量

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `MARS_KEY` | — | API Key **（必填）** |
| `MARS_API_URL` | `https://api.deepseek.com` | API 地址 |
| `MARS_MODEL` | `deepseek-v4-flash` | 模型名 |
| `MARS_MAX_CONTEXT` | `1000000` | 上下文 token 上限 |
| `MARS_MAX_ITER` | `100` | 单轮最大工具迭代 |
| `MARS_LANG` | `en` | 界面语言：`en` / `zh` |
| `MARS_ROUTING` | `off` | Smart Routing：`on` / `off` |
| `MARS_SEARCH_API_KEY` | — | 博查 Web Search API Key |
| `MARS_DEBUG` | — | `=1` 开启调试日志（TUI 内嵌显示） |
| `MARS_PLAIN` | — | `=1` 禁用 TUI，使用单行 REPL |
| `MARS_STREAM` | `1` | `=1`/`on` 启用 SSE 流式输出；`0`/`off` 回退非流式 |
| `MARS_PERMISSION` | `legacy` | 交互模式权限：`legacy` / `read-only` / `workspace-write` / `full-access` |
| `MARSPI_CHECKPOINT_DB` | `.marspicli/checkpoints.db` | Supervisor / DevFlow 图检查点 SQLite 路径 |
| `MARSPI_DEVFLOW_ALLOW_PUSH` | `true` | `=0`/`false` 时 DevFlow 跳过 push（等同 `--no-push`） |

持久化目录：`<cwd>/.marspicli/`（session、memory、loops、providers.json、checkpoints.db）。交互模式默认继续使用 `session/session.json`，`session new` 创建的会话保存在 `session/sessions/<session-id>.json`，每个会话的创建和更新时间保存在旁车元数据文件中，`session list` 会同步生成 `session/index.json`。旧会话可以使用 `default` 作为 ID，或直接运行不带 `--session` 的交互模式。`resume --last` 恢复最近的有效会话，`resume` 显示编号列表。`session list --json` 输出不含本地绝对路径的会话元数据。

CLI 负责读取 `MARS_*` 配置、装配系统提示词和管理会话文件。交互式 Plain、TUI 和 `/loop` 都调用 Core 的 `agent.Run`，运行结束（包括取消）后由 CLI 保存一次会话。`session.json` 沿用原有消息数组格式，并支持从旧 `.tmp` 文件恢复；`/new` 备份后立即保存新会话，`/compact` 成功后立即保存。提示词只为当前已注册的工具生成使用指引。

工具权限由 CLI 的 `PermissionPolicy` 统一决策。交互模式默认 `legacy`，保持原有的工具确认行为。`read-only` 只允许读取类工具；`workspace-write` 对项目内写入和 Shell 请求确认；`full-access` 允许项目内写入和普通 Shell，危险 Shell、项目外路径及 MCP 工具仍请求确认。命令行的 `--permission` 优先于 `MARS_PERMISSION`。`run` 默认使用 `read-only`，无交互审批能力时，策略要求确认的工具会被拒绝。

CLI 在 `internal/tools` 中显式装配文件、Shell、搜索、记忆、技能、RAG、图片和完成工具；Core 提供工具协议、schema、注册表、执行、取消和 provider 生命周期。

Supervisor（`/sv`）与 DevFlow（`/df`）会把 graph Snapshot 写入 checkpoints.db。Esc 中断或 HITL 挂起后可用 `/sv resume` / `/df resume <threadID>` 跨进程续跑（只恢复图状态，不恢复 agent 对话；见 marspi-graph ADR 0004）。`/sv list` / `/df list` 列出可续跑线程。

DevFlow（`/df` / `/devflow`）加载内置 Design→Develop→Review→Test→Push Spec（或 `--workflow path.yaml`）。Push 前 Confirm；`--no-push` 只改代码不推送。

---

## 🧭 Smart Routing

按任务复杂度自动分配模型层级，无需手动切换。

```bash
mkdir -p .marspicli
cp providers.json.example .marspicli/providers.json
# 编辑 api_key
export MARS_ROUTING=on
./marspi-cli
```

**路由策略：**

```
用户输入 → 关键词评分 (30%) → 低/高复杂度直接判定
                               └→ 中等复杂度 → LLM 二次评分 (70%) → 加权混合 → 选择 tier
```

| 层级 | 适用场景 | 示例模型 |
|------|---------|---------|
| 🟢 `low` | 读文件、搜索、简单问答 | `deepseek-v4-flash` |
| 🟡 `medium` | 多文件编辑、调试 | `gpt-4o-mini` |
| 🔴 `high` | 架构设计、大型重构 | `gpt-4o` / `claude-opus` |

---

## 📟 内置命令

| 命令 | 说明 |
|------|------|
| `/q` `/quit` | 退出 |
| `/stop` `/s` | 中断当前任务（TUI 中也可用 `Esc`） |
| `/c` `/compact` | 手动 full compact |
| `/n` `/new` | 新建会话 |
| `/h` `/help` | 帮助 |
| `/l` `/loop <goal>` | Loop Engineering |
| `/lg` `/loopg <goal>` | Graph CodingLoop（实验） |
| `/sv` `/supervise <goal>` | Supervisor（实验；`/sv resume` `/sv list`） |
| `/df` `/devflow <goal>` | DevFlow 流水线（`--workflow` / `--no-push` / `resume` / `list`） |

---

## 📁 项目结构

```
marspi-cli/
├── main.go                 # 入口
├── cmd/
│   ├── cli.go              # Cobra 命令入口与 run 子命令
│   ├── root.go             # App 装配与 Plain 交互
│   ├── repl.go             # TUI 启动与事件接入
│   ├── flashext.go         # Flash-ext 代理
│   └── doctor.go           # 环境诊断
├── internal/
│   ├── config/             # 配置加载
│   ├── events/             # 任务、消息和工具事件关联
│   ├── filecontext/        # 项目文件筛选、引用校验和临时上下文
│   ├── headless/           # 单次执行的文本、JSON 与 JSONL 输出
│   ├── runtime/            # 会话生命周期、取消、审批与工作流
│   ├── flashext/           # OpenAI 兼容代理服务
│   ├── prompt/             # 系统提示词
│   ├── session/            # JSON 会话存储、恢复与备份
│   ├── slash/              # 交互命令注册表、解析与前缀匹配
│   ├── tools/              # CLI 内置工具与显式工具装配
│   ├── tui/                # Bubble Tea 输入、命令与文件补全、审批与渲染
│   ├── i18n/               # 国际化 (en/zh)
│   └── ui/                 # TUI 事件 + Printer + Hooks
└── .marspicli/             # 持久化目录
    └── session/
        ├── session.json    # 兼容旧版本的默认会话
        └── sessions/       # 由 session new 创建的会话
```

---

## 🛠 开发

构建需要 Go 1.25 或更新版本。`marspi-core` 和 `marspi-graph` 使用 `go.mod` 中锁定的 GitHub 版本，无需克隆到相邻目录。

```bash
make test    # 运行测试
make build   # 构建二进制
go install   # 安装到 $GOPATH/bin
```

**调试模式：**

```bash
export MARS_DEBUG=1
./marspi-cli
```

调试日志将在 TUI 中内嵌显示（plain 模式写 stderr），包含请求/响应摘要、工具调用等。

---

## 📄 License

[Apache License 2.0](LICENSE)
