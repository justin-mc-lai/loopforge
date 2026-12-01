package tracker

// YunxiaoStatusName maps Yunxiao Projex issue status to LoopForge local status.
// Known status ids are mapped first; unknown ids fall back to name keyword matching.
func YunxiaoStatusName(id, name string) string {
	switch id {
	case "100005":
		return "todo"
	case "100011":
		return "done"
	}
	switch {
	case name == "":
		return "todo"
	case name == "测试中":
		return "doing"
	case name == "已取消":
		return "cancelled"
	case name == "待处理" || name == "待开发" || name == "设计中":
		return "todo"
	case name == "开发完成":
		return "doing"
	}
	return "todo"
}
