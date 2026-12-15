package tool

import (
	"context"
	"encoding/json"
	"regexp"
)

// Durable-foothold tools (P0-3): hold / hold_list / hold_release. Opt-in; added
// alongside the interactive-shell family (they operate on PTY shells). A held shell
// survives Session.Close; drive it with the normal shell_send/shell_read by its hold
// id (they resolve held shells), and release it with hold_release. See hold.go.

// HoldTools returns the three foothold tools.
func HoldTools() []CoreTool {
	return []CoreTool{NewHold(), NewHoldList(), NewHoldRelease()}
}

// NewHold promotes a live interactive session to a durable foothold, or opens a new
// held shell directly.
func NewHold() CoreTool {
	desc := "把一个交互会话变成【持久据点(foothold)】：会话在当前 agent 会话(Session)结束后仍存活，不被 Session 关闭/清理杀掉，也不受空闲回收影响(据点就该长期挂着)。两种用法：① 传 session_id：把一个已开的 shell_open 会话提升为据点；② 传 command：直接开一个持久 shell(如交互式反弹 shell、'ssh user@host'、msfconsole 会话、长期隧道)。返回 hold_id。之后照常用 shell_send/shell_read(传该 id)操作，hold_list 查看，hold_release 释放。据点仍以降权 exec 身份运行(隔离边界不变)。"
	schema := obj(map[string]any{
		"session_id":   strProp("把这个已存在的交互会话(shell_open 返回的 sh_ id)提升为持久据点"),
		"command":      strProp("或：直接开一个持久 shell 运行的交互程序"),
		"prompt_regex": strProp("可选：命令完成判定提示符正则(用于后续 shell_send 的 wait)"),
		"rows":         intProp("可选：PTY 行数(默认 24)"),
		"cols":         intProp("可选：PTY 列数(默认 80)"),
	})
	return sessTool("hold", desc, schema, false, func(_ context.Context, in json.RawMessage, tc *ToolContext) (Result, error) {
		m, errR := sessManager(tc)
		if errR != nil {
			return *errR, nil
		}
		var a struct {
			SessionID   string `json:"session_id"`
			Command     string `json:"command"`
			PromptRegex string `json:"prompt_regex"`
			Rows        int    `json:"rows"`
			Cols        int    `json:"cols"`
		}
		_ = json.Unmarshal(in, &a)
		if a.SessionID != "" {
			id, ok := promoteSession(m, a.SessionID)
			if !ok {
				return Errorf("会话不存在或已不可提升: " + a.SessionID), nil
			}
			return jsonResult(map[string]any{"hold_id": id, "promoted_from": a.SessionID, "state": "held"})
		}
		if a.Command == "" {
			return Errorf("需要 session_id(提升已有会话) 或 command(新开据点) 其一"), nil
		}
		var pr *regexp.Regexp
		if a.PromptRegex != "" {
			re, err := regexp.Compile(a.PromptRegex)
			if err != nil {
				return Errorf("prompt_regex 无效: " + err.Error()), nil
			}
			pr = re
		}
		var workDir string
		var env []string
		if tc != nil {
			workDir, env = tc.WorkingDir, tc.Env
		}
		s, err := heldStoreGet().openShell(a.Command, workDir, env, a.Rows, a.Cols, pr, "direct")
		if err != nil {
			return Errorf("开启据点失败: " + err.Error()), nil
		}
		return jsonResult(map[string]any{"hold_id": s.id, "state": "held", "command": a.Command})
	})
}

// NewHoldList lists every durable foothold.
func NewHoldList() CoreTool {
	return sessTool("hold_list", "列出所有持久据点(foothold)及状态(id/命令/状态/来源会话/空闲与存活时长)。据点跨 agent 会话存活。", obj(map[string]any{}), true, func(_ context.Context, _ json.RawMessage, _ *ToolContext) (Result, error) {
		return jsonResult(map[string]any{"holds": heldStoreGet().list()})
	})
}

// NewHoldRelease kills and drops a foothold.
func NewHoldRelease() CoreTool {
	schema := obj(map[string]any{"hold_id": strProp("要释放的据点 id(hold_list 返回)")}, "hold_id")
	return sessTool("hold_release", "释放一个持久据点：杀掉进程、关闭 PTY、从据点表移除。", schema, false, func(_ context.Context, in json.RawMessage, _ *ToolContext) (Result, error) {
		var a struct {
			HoldID string `json:"hold_id"`
		}
		_ = json.Unmarshal(in, &a)
		if a.HoldID == "" {
			return Errorf("hold_id 必填"), nil
		}
		ec, ok := heldStoreGet().release(a.HoldID)
		if !ok {
			return Errorf("据点不存在: " + a.HoldID), nil
		}
		return jsonResult(map[string]any{"released": a.HoldID, "exit_code": exitOrNil(ec)})
	})
}
