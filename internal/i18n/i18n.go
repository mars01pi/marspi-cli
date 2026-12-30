// Package i18n 提供中英双语文案。
package i18n

// pair 是一个 {zh,en} 文案对。
type pair struct{ zh, en string }

var dict = map[string]pair{
	"tui.more":                      {"另有 %d 行", "%d more lines"},
	"tui.preview":                   {"预览 %d 行", "%d lines"},
	"tui.collapse":                  {"Ctrl+O 收起工具", "Ctrl+O collapse"},
	"tui.send":                      {"Enter 发送", "Enter send"},
	"tui.tools":                     {"Ctrl+O 工具", "Ctrl+O tools"},
	"tui.slash":                     {"/ 命令", "/ commands"},
	"tui.attach":                    {"@ 文件", "@ files"},
	"tui.think":                     {"Ctrl+B 思考", "Ctrl+B thought"},
	"tui.you":                       {"你", "You"},
	"tui.confirmed":                 {"已确认", "Confirmed"},
	"tui.declined":                  {"已拒绝", "Declined"},
	"tui.stopping":                  {"正在停止…", "Stopping…"},
	"tui.yn":                        {"输入 y 或 n", "y or n"},
	"tui.usage":                     {"第 %d 轮 | 输入 %s / 输出 %s | 上下文 %d%%", "round %d | %s in / %s out | ctx %d%%"},
	"tui.round":                     {"── 第 %d 轮 ──", "── round %d ──"},
	"tui.commands":                  {"查看命令", "Browse commands"},
	"tui.files":                     {"引用文件", "Attach a file"},
	"tui.newline":                   {"插入换行", "Insert a newline"},
	"tui.prompt":                    {"描述任务，或输入 @ 引用文件", "Describe a task or use @ to attach a file"},
	"tui.running":                   {"执行中…", "Running…"},
	"tui.stop":                      {"Esc 取消任务", "Esc stop"},
	"tui.scrolled":                  {"PgDn 查看最新消息", "PgDn to latest"},
	"tui.thought":                   {"已展开思考 · Ctrl+B 收起", "Thought expanded · Ctrl+B collapse"},
	"tui.nothought":                 {"暂无可展开的思考记录", "No thought block to expand"},
	"approval.title":                {"确认操作", "Confirm action"},
	"approval.keys":                 {"Y 允许 · N/Esc 拒绝 · Ctrl+C 取消任务", "Y allow · N/Esc deny · Ctrl+C cancel"},
	"approval.answer":               {"请输入 y 或 n，再按 Enter", "Type y or n, then Enter"},
	"diff.stale":                    {"审批期间文件发生变化，请重新检查后再试", "File changed during approval. Review and retry."},
	"diff.create":                   {"新建文件 %s？", "Create %s?"},
	"diff.overwrite":                {"覆盖文件 %s？", "Overwrite %s?"},
	"diff.edit":                     {"编辑文件 %s？", "Edit %s?"},
	"diff.unchanged":                {"文件内容无变化", "No content changes"},
	"diff.large":                    {"文件较大，省略预览（%d → %d 字节）", "Large file, preview omitted (%d → %d bytes)"},
	"diff.binary":                   {"非文本文件，省略预览（%d → %d 字节）", "Binary file, preview omitted (%d → %d bytes)"},
	"diff.unavailable":              {"无法生成预览", "Preview unavailable"},
	"diff.partial":                  {"仅显示部分差异，批准后将应用全部修改", "Partial preview. Approval applies the entire change."},
	"diff.omitted":                  {"… 已省略 %d 行", "… %d lines omitted"},
	"tool.call":                     {"工具调用", "Tool call"},
	"tool.result.ok":                {"成功应用", "Applied successfully"},
	"tool.result.fail":              {"执行失败", "Execution failed"},
	"tool.denied":                   {"已拒绝", "Denied by user"},
	"tool.canceled":                 {"已取消", "Canceled"},
	"tool.timeout":                  {"执行超时", "Timed out"},
	"llm.thinking":                  {"思考中", "Thinking"},
	"llm.thinking.done":             {"思考完成 · %d 行", "Thought · %d lines"},
	"llm.thinking.done_empty":       {"思考完成", "Thought"},
	"llm.output":                    {"输出", "Output"},
	"context.compact":               {"上下文压缩", "Context compact"},
	"context.compact.strategy":      {"策略", "Strategy"},
	"context.round":                 {"轮次", "round"},
	"context.tokens_in_out":         {"tokens 输入/输出", "tokens in/out"},
	"cli.welcome":                   {"Marspi CLI — 基于大模型的命令行编程助手", "Marspi CLI — Large Model CLI Assistant"},
	"cli.help_intro":                {"内置命令:", "Built-in commands:"},
	"files.completion":              {"Tab 选中文件 · ↑↓ 选择 · Esc 收起", "Tab attach · ↑↓ select · Esc close"},
	"files.loading":                 {"正在搜索项目文件…", "Searching project files…"},
	"files.failed":                  {"文件搜索失败 ", "File search failed "},
	"files.empty":                   {"没有匹配的项目文件", "No matching project files"},
	"files.attached":                {"已选 %d 个文件 · Enter 发送 · 删除标记取消引用", "%d file(s) attached · Enter send · Delete a mention to detach"},
	"cli.completion":                {"Tab 补全 · ↑↓ 选择 · Esc 收起 · Enter 提交输入", "Tab complete · ↑↓ select · Esc close · Enter submit input"},
	"command/quit":                  {"退出程序", "Quit"},
	"command/compact":               {"手动压缩当前会话（释放上下文空间）", "Manually compact current session"},
	"command/new":                   {"结束当前会话并创建一个全新的会话", "End current session and start a new one"},
	"command/help":                  {"显示本帮助信息", "Show this help info"},
	"command/goal":                  {"[已废弃] 请改用 /loop", "[deprecated] Use /loop instead"},
	"command/loop":                  {"启动循环工程完成你的目标", "Start Loop Engineering to complete your goal"},
	"command/devflow":               {"DevFlow 可配置流水线（Design→…→Push；/df resume|/df list|--workflow|--no-push）", "DevFlow configurable pipeline (Design→…→Push; /df resume|/df list|--workflow|--no-push)"},
	"command/loopg":                 {"用 marspi-graph 跑循环工程（实验）", "Run Loop Engineering via marspi-graph (experimental)"},
	"command/supervise":             {"Supervisor 动态调度（实验；派 coder 前确认；/sv resume|/sv list）", "Supervisor multi-agent (experimental; confirms before coder; /sv resume|/sv list)"},
	"command/stop":                  {"中断当前任务", "Stop the current task"},
	"safety.warn.dangerous_command": {"检测到危险命令", "Dangerous command detected"},
	"safety.danger.rm":              {"文件删除", "File deletion"},
	"safety.danger.mkfs":            {"磁盘格式化或分区", "Disk formatting or partition"},
	"safety.danger.chmod":           {"危险权限修改", "Dangerous permission change"},
	"safety.danger.sudo":            {"提权操作", "Privilege escalation"},
	"safety.danger.kill":            {"危险进程操作", "Dangerous process operation"},
	"safety.danger.env":             {"环境变量或系统配置修改", "Environment or system config change"},
	"safety.danger.history":         {"清理历史/日志", "History/log clearing"},
}

// lang 是进程级语言设置，默认英文。由 SetLang 初始化。
var lang = "en"

// SetLang 设置全局语言（"zh" 或 "en"）。
func SetLang(l string) {
	if l == "zh" {
		lang = "zh"
	} else {
		lang = "en"
	}
}

// T 返回 key 对应的当前语言文案，缺失返回空串。
func T(key string) string {
	p, ok := dict[key]
	if !ok {
		return ""
	}
	if lang == "zh" {
		return p.zh
	}
	return p.en
}
