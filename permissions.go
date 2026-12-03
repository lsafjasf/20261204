package main

// Role 决定调用方可见的事件字段。字段权限在执行时套用，
// 保存的查询只存问题与计划，因此无法绕过字段权限。
type Role struct {
	Name   string
	Fields map[string]bool // 允许返回的字段
}

var roles = map[string]Role{
	"admin": {
		Name: "admin",
		Fields: map[string]bool{
			"caller": true, "tool": true, "risk": true, "summary": true,
			"args": true, "result": true, "trace": true,
		},
	},
	"auditor": {
		Name: "auditor",
		Fields: map[string]bool{
			"caller": true, "tool": true, "risk": true, "summary": true, "trace": true,
		},
	},
	"viewer": {
		Name: "viewer",
		Fields: map[string]bool{
			"tool": true, "risk": true, "summary": true,
		},
	},
}

func roleFor(name string) Role {
	if r, ok := roles[name]; ok {
		return r
	}
	return roles["viewer"]
}

// ApplyFieldPermissions 按角色裁剪事件字段；Trace 仅在有权限时关联返回。
func ApplyFieldPermissions(role Role, events []Event, traces map[string]Trace) []EventView {
	views := make([]EventView, 0, len(events))
	for _, e := range events {
		v := EventView{ID: e.ID, Timestamp: e.Timestamp}
		if role.Fields["caller"] {
			v.Caller = e.Caller
		}
		if role.Fields["tool"] {
			v.Tool = e.Tool
		}
		if role.Fields["risk"] {
			v.Risk = e.Risk
		}
		if role.Fields["summary"] {
			v.Summary = e.Summary
		}
		if role.Fields["args"] {
			v.Args = e.Args
		}
		if role.Fields["result"] {
			v.Result = e.Result
		}
		if role.Fields["trace"] {
			v.TraceID = e.TraceID
			if t, ok := traces[e.TraceID]; ok {
				tr := t
				v.Trace = &tr
			}
		}
		views = append(views, v)
	}
	return views
}
