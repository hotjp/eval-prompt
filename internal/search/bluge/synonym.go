// Package bluge provides Bluge-based search implementation with gse tokenizer.
package bluge

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// SynonymTable maps terms to their synonyms for query expansion.
type SynonymTable struct {
	mu          sync.RWMutex
	table       map[string][]string
	reverse     map[string][]string // built on-demand
	runtimeFile string              // path to runtime synonym JSON file
}

var defaultSynonymTable *SynonymTable
var once sync.Once

// DefaultSynonymTable returns a package-level singleton synonym table.
func DefaultSynonymTable() *SynonymTable {
	once.Do(func() {
		defaultSynonymTable = NewSynonymTable(DefaultSynonyms())
	})
	return defaultSynonymTable
}

// NewSynonymTable creates a new synonym table with the given entries.
func NewSynonymTable(entries map[string][]string) *SynonymTable {
	st := &SynonymTable{
		table: make(map[string][]string),
	}
	for k, v := range entries {
		st.table[k] = v
	}
	return st
}

// Get returns synonyms for a term.
func (st *SynonymTable) Get(term string) []string {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.table[term]
}

// Add adds a synonym entry. If key already exists, appends to its synonym list.
func (st *SynonymTable) Add(term string, synonyms []string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.table[term] = append(st.table[term], synonyms...)
	st.reverse = nil // invalidate cache
}

// Set replaces synonyms for a term.
func (st *SynonymTable) Set(term string, synonyms []string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.table[term] = synonyms
	st.reverse = nil // invalidate cache
}

// Merge merges another synonym table into this one.
func (st *SynonymTable) Merge(other *SynonymTable) {
	st.mu.Lock()
	defer st.mu.Unlock()
	other.mu.RLock()
	defer other.mu.RUnlock()
	for k, v := range other.table {
		st.table[k] = append(st.table[k], v...)
	}
	st.reverse = nil // invalidate cache
}

// SetRuntimeFile sets the path for persisting runtime synonyms.
func (st *SynonymTable) SetRuntimeFile(path string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.runtimeFile = path
}

// LoadRuntime loads runtime synonyms from the JSON file and merges them
// with the existing table. This is called on startup.
func (st *SynonymTable) LoadRuntime() error {
	st.mu.Lock()
	defer st.mu.Unlock()

	if st.runtimeFile == "" {
		return nil
	}

	data, err := os.ReadFile(st.runtimeFile)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}

	var runtime map[string][]string
	if err := json.Unmarshal(data, &runtime); err != nil {
		return err
	}

	for k, v := range runtime {
		st.table[k] = v
	}
	st.reverse = nil // invalidate cache
	return nil
}

// AddSynonym adds synonyms for a word, replacing any existing synonyms.
// It persists the change to the runtime JSON file.
func (st *SynonymTable) AddSynonym(word string, synonyms []string) error {
	st.mu.Lock()
	defer st.mu.Unlock()

	st.table[word] = synonyms
	st.reverse = nil // invalidate cache

	return st.persistLocked()
}

// RemoveSynonym removes a word and all its synonyms from the table.
// It persists the change to the runtime JSON file.
func (st *SynonymTable) RemoveSynonym(word string) error {
	st.mu.Lock()
	defer st.mu.Unlock()

	delete(st.table, word)
	st.reverse = nil // invalidate cache

	return st.persistLocked()
}

// persistLocked saves the runtime synonyms to the JSON file.
// Caller must hold st.mu.
func (st *SynonymTable) persistLocked() error {
	if st.runtimeFile == "" {
		return nil
	}

	// Build runtime-only data (only entries that are not in defaults)
	runtime := make(map[string][]string)
	defaults := DefaultSynonyms()
	for k, v := range st.table {
		// Only persist if differs from default
		if defVal, ok := defaults[k]; !ok || !slicesEqual(defVal, v) {
			runtime[k] = v
		}
	}

	data, err := json.MarshalIndent(runtime, "", "  ")
	if err != nil {
		return err
	}

	dir := filepath.Dir(st.runtimeFile)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	return os.WriteFile(st.runtimeFile, data, 0644)
}

// slicesEqual reports whether two string slices have the same elements.
func slicesEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// DefaultSynonyms returns the default Chinese-English synonym pairs.
func DefaultSynonyms() map[string][]string {
	return map[string][]string{
		// Chinese to English
		"计算":     {"calculator", "calculation", "compute"},
		"数学":     {"math", "mathematics", "algebra", "arithmetic"},
		"搜索":     {"search", "query", "find"},
		"排序":     {"sort", "order", "ranking"},
		"文件":     {"file", "document"},
		"目录":     {"directory", "folder", "path"},
		"代码":     {"code", "programming", "script"},
		"开发":     {"development", "develop", "build"},
		"测试":     {"test", "testing", "verify"},
		"错误":     {"error", "bug", "issue"},
		"修复":     {"fix", "repair", "correct"},
		"添加":     {"add", "insert", "create"},
		"删除":     {"delete", "remove", "drop"},
		"更新":     {"update", "modify", "edit"},
		"查询":     {"query", "search", "lookup"},
		"显示":     {"display", "show", "render"},
		"配置":     {"config", "configuration", "settings"},
		"设置":     {"settings", "configure", "setup"},
		"管理":     {"manage", "management", "admin"},
		"系统":     {"system", "platform"},
		"应用":     {"application", "app", "use"},
		"数据":     {"data", "information"},
		"网络":     {"network", "web", "internet"},
		"服务":     {"service", "server"},
		"客户端":   {"client", "frontend"},
		"服务器":   {"server", "backend"},
		"用户":     {"user", "customer"},
		"接口":     {"interface", "API"},
		"函数":     {"function", "method"},
		"变量":     {"variable", "var"},
		"字符串":   {"string", "text"},
		"数组":     {"array", "list"},
		"对象":     {"object", "entity"},
		"类":       {"class", "type"},
		"模块":     {"module", "component"},
		"包":       {"package", "bundle"},
		"库":       {"library", "lib"},
		"框架":     {"framework", "arch"},
		"架构":     {"architecture", "structure"},
		"设计":     {"design", "plan"},
		"实现":     {"implement", "realize"},
		"运行":     {"run", "execute", "start"},
		"停止":     {"stop", "terminate", "end"},
		"重启":     {"restart", "reboot"},
		"加载":     {"load", "import"},
		"保存":     {"save", "persist", "store"},
		"读取":     {"read", "load"},
		"写入":     {"write", "output"},
		"转换":     {"convert", "transform"},
		"解析":     {"parse", "analyze"},
		"验证":     {"validate", "verify"},
		"比较":     {"compare", "match"},
		"合并":     {"merge", "combine"},
		"拆分":     {"split", "divide"},
		"复制":     {"copy", "clone"},
		"移动":     {"move", "transfer"},
		"重命名":   {"rename", "rename"},
		"压缩":     {"compress", "zip"},
		"解压":     {"decompress", "unzip"},
		"加密":     {"encrypt", "cipher"},
		"解密":     {"decrypt", "decipher"},
		"登录":     {"login", "signin", "auth"},
		"登出":     {"logout", "signout"},
		"注册":     {"register", "signup"},
		"授权":     {"authorize", "permission"},
		"认证":     {"authenticate", "verify"},
		"安全":     {"security", "safe"},
		"性能":     {"performance", "speed"},
		"优化":     {"optimize", "improve"},
		"监控":     {"monitor", "watch"},
		"日志":     {"log", "logging"},
		"调试":     {"debug", "troubleshoot"},
		"部署":     {"deploy", "release"},
		"构建":     {"build", "compile"},
		"打包":     {"package", "bundle"},
		"安装":     {"install", "setup"},
		"卸载":     {"uninstall", "remove"},
		"启动":     {"start", "launch"},
		"关闭":     {"close", "shutdown"},
		"初始化":   {"init", "initialize"},
		"销毁":     {"destroy", "cleanup"},
		"资源":     {"resource", "asset"},
		"任务":     {"task", "job"},
		"作业":     {"job", "work"},
		"流程":     {"process", "workflow"},
		"工作流":   {"workflow", "pipeline"},
		"管道":     {"pipeline", "channel"},
		"队列":     {"queue", "buffer"},
		"缓存":     {"cache", "buffer"},
		"内存":     {"memory", "RAM"},
		"磁盘":     {"disk", "storage"},
		"存储":     {"storage", "store"},
		"数据库":   {"database", "DB"},
		"表":       {"table", "grid"},
		"记录":     {"record", "row"},
		"字段":     {"field", "column"},
		"键":       {"key", "index"},
		"索引":     {"index", "search"},
		"视图":     {"view", "display", "perspective"},
		"模板":     {"template", "pattern"},
		"示例":     {"example", "sample"},
		"案例":     {"case", "example"},
		"文档":     {"document", "doc"},
		"注释":     {"comment", "note"},
		"描述":     {"description", "describe"},
		"说明":     {"explanation", "spec"},
		"指南":     {"guide", "manual"},
		"教程":     {"tutorial", "course"},
		"参考":     {"reference", "ref"},
		"手册":     {"manual", "handbook"},
		"规范":     {"spec", "standard"},
		"协议":     {"protocol", "agreement"},
		"格式":     {"format", "schema"},
		"类型":     {"type", "kind"},
		"状态":     {"state", "status"},
		"版本":     {"version", "edition"},
		"标识":     {"identifier", "ID"},
		"名称":     {"name", "title"},
		"标题":     {"title", "heading"},
		"摘要":     {"summary", "abstract"},
		"概述":     {"overview", "outline"},
		"详情":     {"detail", "details"},
		"信息":     {"information", "info"},
		"消息":     {"message", "msg"},
		"内容":     {"content", "body"},
		"主体":     {"main", "primary"},
		"辅助":     {"auxiliary", "secondary"},
		"默认":     {"default", "builtin"},
		"自定义":   {"custom", "user-defined"},
		"全局":     {"global", "public"},
		"局部":     {"local", "private"},
		"内部":     {"internal", "inner"},
		"外部":     {"external", "outer"},
		"公开":     {"public", "open"},
		"私有":     {"private", "hidden"},
		"隐藏":     {"hidden", "conceal"},
		"可见":     {"visible", "visible"},
		"启用":     {"enable", "activate"},
		"禁用":     {"disable", "deactivate"},
		"激活":     {"activate", "enable"},
		"停用":     {"deactivate", "disable"},
		"连接":     {"connect", "link"},
		"断开":     {"disconnect", "unlink"},
		"同步":     {"synchronize", "sync"},
		"异步":     {"asynchronous", "async"},
		"阻塞":     {"block", "wait"},
		"非阻塞":   {"non-blocking", "async"},
		"超时":     {"timeout", "expire"},
		"等待":     {"wait", "await"},
		"通知":     {"notify", "notify"},
		"提醒":     {"remind", "alert"},
		"警告":     {"warning", "warn"},
		"异常":     {"exception", "exception"},
		"失败":     {"fail", "failure"},
		"成功":     {"success", "succeed"},
		"完成":     {"complete", "finish"},
		"取消":     {"cancel", "abort"},
		"终止":     {"terminate", "end"},
		"中断":     {"interrupt", "break"},
		"跳过":     {"skip", "bypass"},
		"重试":     {"retry", "retry"},
		"回滚":     {"rollback", "undo"},
		"提交":     {"commit", "submit"},
		"确认":     {"confirm", "ack"},
		"接受":     {"accept", "agree"},
		"拒绝":     {"reject", "refuse"},
		"批准":     {"approve", "authorize"},
		"驳回":     {"reject", "deny"},
		"同意":     {"agree", "consent"},
		"否认":     {"deny", "refuse"},
		"发现":     {"discover", "find"},
		"检测":     {"detect", "check"},
		"诊断":     {"diagnose", "analyze"},
		"分析":     {"analyze", "parse"},
		"处理":     {"process", "handle"},
		"响应":     {"response", "reply"},
		"请求":     {"request", "req"},
		"调用":     {"call", "invoke"},
		"返回":     {"return", "result"},
		"传递":     {"pass", "transfer"},
		"转发":     {"forward", "redirect"},
		"路由":     {"route", "path"},
		"匹配":     {"match", "fit"},
		"过滤":     {"filter", "select"},
		"筛选":     {"filter", "screen"},
		"排除":     {"exclude", "omit"},
		"包含":     {"include", "contain"},
		"属于":     {"belong", "member"},
		"基于":     {"based", "according"},
		"关于":     {"about", "regarding"},
		"对于":     {"for", "to"},
		"通过":     {"through", "via"},
		"根据":     {"according", "based"},
		"由于":     {"due", "because"},
		"为了":     {"for", "in order to"},
		"如果":     {"if", "when"},
		"当":       {"when", "at"},
		"则":       {"then", "otherwise"},
		"否则":     {"else", "otherwise"},
		"但是":     {"but", "however"},
		"而且":     {"and", "also"},
		"或者":     {"or", "else"},
		"并且":     {"and", "plus"},
		"虽然":     {"although", "though"},
		"即使":     {"even", "if"},
		"只要":     {"as long as", "if", "provided"},
		"除非":     {"unless", "except"},
		"无论":     {"regardless", "whether"},
	}
}