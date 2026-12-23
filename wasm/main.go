// SPDX-License-Identifier: Apache-2.0
// Copyright Authors of K9s

//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"syscall/js"

	"github.com/derailed/tcell/v2"
	"github.com/derailed/tview"
)

type demoApp struct {
	app         *tview.Application
	screen      *xtermScreen
	header      *tview.TextView
	prompt      *tview.InputField
	promptMode  string // "", ":", "/"
	table       *tview.Table
	detail      *tview.TextView
	agentPane   *tview.Flex
	agentLog    *tview.TextView
	agentInput  *tview.InputField
	body        *tview.Flex
	root        *tview.Flex
	view        string // pods, deployments, nodes, gpu, contexts
	filter      string
	grouped     bool
	faultsOnly  bool
	showAgent   bool
	showingText bool
}

func main() {
	ready := make(chan struct{})
	js.Global().Set("__scryStart", js.FuncOf(func(_ js.Value, args []js.Value) any {
		cols := 120
		rows := 32
		if len(args) >= 2 {
			cols = args[0].Int()
			rows = args[1].Int()
		}
		var writeFn js.Value
		if len(args) >= 3 {
			writeFn = args[2]
		}
		go startDemo(cols, rows, writeFn)
		return nil
	}))
	<-ready
}

func startDemo(cols, rows int, writeFn js.Value) {
	scr := newXtermScreen(cols, rows, writeFn)
	js.Global().Set("__scryInput", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) > 0 {
			scr.feedKey(args[0].String())
		}
		return nil
	}))
	js.Global().Set("__scryResize", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) >= 2 {
			scr.resize(args[0].Int(), args[1].Int())
		}
		return nil
	}))

	d := &demoApp{
		app:    tview.NewApplication().SetScreen(scr),
		screen: scr,
		view:   "pods",
	}
	d.buildUI()
	d.renderHeader()
	d.renderTable()

	if err := d.app.Run(); err != nil {
		fmt.Println("scry wasm error:", err)
	}
}

func (d *demoApp) buildUI() {
	bg := tcell.NewRGBColor(0x14, 0x14, 0x14)
	tview.Styles.PrimitiveBackgroundColor = bg
	tview.Styles.ContrastBackgroundColor = tcell.NewRGBColor(0x26, 0x26, 0x26)
	tview.Styles.PrimaryTextColor = tcell.NewRGBColor(0xe6, 0xe6, 0xe6)
	tview.Styles.BorderColor = tcell.NewRGBColor(0x44, 0x44, 0x44)

	d.header = tview.NewTextView().SetDynamicColors(true).SetWrap(false)
	d.header.SetBackgroundColor(bg)

	d.prompt = tview.NewInputField().
		SetFieldBackgroundColor(tcell.NewRGBColor(0x1e, 0x1e, 0x1e)).
		SetFieldTextColor(tcell.ColorWhite).
		SetLabelColor(tcell.NewRGBColor(0x4f, 0xd1, 0xc5))
	d.prompt.SetBackgroundColor(bg)
	d.prompt.SetDoneFunc(func(key tcell.Key) {
		val := strings.TrimSpace(d.prompt.GetText())
		mode := d.promptMode
		d.closePrompt()
		if key != tcell.KeyEnter {
			return
		}
		switch mode {
		case ":":
			d.runCommand(val)
		case "/":
			d.filter = val
			d.renderTable()
			d.renderHeader()
		}
	})

	d.table = tview.NewTable().
		SetFixed(1, 0).
		SetSelectable(true, false).
		SetSelectedStyle(tcell.StyleDefault.Background(tcell.NewRGBColor(0x2e, 0x2e, 0x2e)).Foreground(tcell.ColorWhite).Bold(true))
	d.table.SetBorder(true).SetBorderColor(tcell.NewRGBColor(0x44, 0x44, 0x44))
	d.table.SetBackgroundColor(bg)

	d.detail = tview.NewTextView().SetDynamicColors(true).SetScrollable(true)
	d.detail.SetBorder(true).SetBorderColor(tcell.NewRGBColor(0x4f, 0xd1, 0xc5))
	d.detail.SetBackgroundColor(bg)

	d.agentLog = tview.NewTextView().SetDynamicColors(true).SetScrollable(true).SetWrap(true)
	d.agentLog.SetBackgroundColor(bg)
	d.agentLog.SetText("[#4fd1c5::b]scry agent [gray](demo · read-only)[-]\n\n" +
		"[#a8a8a8]Ask about this 5-cluster fleet (including H100/A100 GPUs). Try:\n" +
		"• why is settlement-worker crashing?\n" +
		"• show idle gpus\n" +
		"• fleet health[-]\n")

	d.agentInput = tview.NewInputField().
		SetLabel("› ").
		SetLabelColor(tcell.NewRGBColor(0x4f, 0xd1, 0xc5)).
		SetFieldBackgroundColor(tcell.NewRGBColor(0x1e, 0x1e, 0x1e)).
		SetFieldTextColor(tcell.ColorWhite)
	d.agentInput.SetBackgroundColor(bg)
	d.agentInput.SetDoneFunc(func(key tcell.Key) {
		if key == tcell.KeyEscape {
			d.app.SetFocus(d.table)
			return
		}
		if key != tcell.KeyEnter {
			return
		}
		q := strings.TrimSpace(d.agentInput.GetText())
		if q == "" {
			return
		}
		d.agentInput.SetText("")
		d.handleAgentPrompt(q)
	})

	d.agentPane = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.agentLog, 0, 1, false).
		AddItem(d.agentInput, 1, 0, true)
	d.agentPane.SetBorder(true).SetTitle(" agent [ask] ").SetBorderColor(tcell.NewRGBColor(0x4f, 0xd1, 0xc5))
	d.agentPane.SetBackgroundColor(bg)

	d.body = tview.NewFlex().SetDirection(tview.FlexColumn).
		AddItem(d.table, 0, 1, true)

	d.root = tview.NewFlex().SetDirection(tview.FlexRow).
		AddItem(d.header, 3, 0, false).
		AddItem(d.body, 0, 1, true)

	d.app.SetInputCapture(d.onKey)
	d.app.SetRoot(d.root, true).SetFocus(d.table)
}

func (d *demoApp) onKey(ev *tcell.EventKey) *tcell.EventKey {
	if d.promptMode != "" {
		return ev
	}
	if d.showAgent && d.app.GetFocus() == d.agentInput {
		if ev.Key() == tcell.KeyCtrlY {
			d.toggleAgent()
			return nil
		}
		return ev
	}

	switch ev.Key() {
	case tcell.KeyCtrlY:
		d.toggleAgent()
		return nil
	case tcell.KeyCtrlZ:
		d.faultsOnly = !d.faultsOnly
		d.renderTable()
		d.renderHeader()
		return nil
	case tcell.KeyEscape:
		if d.showingText {
			d.showingText = false
			d.rebuildBody()
			return nil
		}
		if d.filter != "" {
			d.filter = ""
			d.renderTable()
			d.renderHeader()
			return nil
		}
		return nil
	case tcell.KeyRune:
		switch ev.Rune() {
		case ':':
			d.openPrompt(":", ":")
			return nil
		case '/':
			d.openPrompt("/", "/")
			return nil
		case 'G':
			d.grouped = !d.grouped
			d.renderTable()
			d.renderHeader()
			return nil
		case 'l':
			d.showDetail("logs")
			return nil
		case 'd':
			d.showDetail("describe")
			return nil
		case 'y':
			d.showDetail("yaml")
			return nil
		case '?':
			d.showHelp()
			return nil
		}
	}
	return ev
}

func (d *demoApp) openPrompt(mode, label string) {
	d.promptMode = mode
	d.prompt.SetLabel(label + " ")
	d.prompt.SetText("")
	d.root.Clear().
		AddItem(d.header, 3, 0, false).
		AddItem(d.prompt, 1, 0, true).
		AddItem(d.body, 0, 1, false)
	d.app.SetFocus(d.prompt)
}

func (d *demoApp) closePrompt() {
	d.promptMode = ""
	d.root.Clear().
		AddItem(d.header, 3, 0, false).
		AddItem(d.body, 0, 1, true)
	d.app.SetFocus(d.table)
}

func (d *demoApp) toggleAgent() {
	d.showAgent = !d.showAgent
	d.rebuildBody()
	d.renderHeader()
	if d.showAgent {
		d.app.SetFocus(d.agentInput)
	} else {
		d.app.SetFocus(d.table)
	}
}

func (d *demoApp) rebuildBody() {
	d.body.Clear()
	if d.showingText {
		d.body.AddItem(d.detail, 0, 1, true)
	} else {
		d.body.AddItem(d.table, 0, 1, !d.showAgent)
	}
	if d.showAgent {
		d.body.AddItem(d.agentPane, 46, 0, true)
	}
}

func (d *demoApp) runCommand(cmd string) {
	c := strings.ToLower(strings.TrimSpace(cmd))
	switch c {
	case "po", "pod", "pods":
		d.view = "pods"
	case "dp", "deploy", "deployments":
		d.view = "deployments"
	case "no", "node", "nodes":
		d.view = "nodes"
	case "gpu", "gpus":
		d.view = "gpu"
	case "ctx", "context", "contexts", "fleet":
		d.view = "contexts"
	default:
		return
	}
	d.showingText = false
	d.rebuildBody()
	d.renderTable()
	d.renderHeader()
}

func (d *demoApp) renderHeader() {
	flags := ""
	if d.grouped {
		flags += " [#4fd1c5]grouped[-]"
	}
	if d.faultsOnly {
		flags += " [#e25817]faults-only[-]"
	}
	if d.filter != "" {
		flags += fmt.Sprintf(" [#ffc21a]/%s[-]", d.filter)
	}
	agentSt := "[#a8a8a8]agent: idle[-]"
	if d.showAgent {
		agentSt = "[#4fd1c5]agent: open[-]"
	}
	line1 := fmt.Sprintf(" [#7aa2cc::b]fleet:prod+gpu[-] [#ffc21a][MIXED][-] · ns [#ffffff::b]all[-]%s                    cpu [#72b58e]━━━━[#585858]──────[-] 46%%  mem [#ffc21a]━━━━━━[#585858]────[-] 64%%   [#4fd1c5::b]SCRY[-]", flags)
	line2 := " [#72b58e]4/5 reachable[-] · [#e25817]1 offline (edge-apse2)[-]   nodes [#72b58e]114/120[-]   gpus [#4fd1c5]160 (128 H100, 32 A100)[-]   [#72b58e]⇣ live[-]"
	line3 := fmt.Sprintf(" [#a8a8a8]<:> view (:pods :dp :nodes :gpu :ctx)  </> filter  <G> group  <ctrl-z> faults  <l> logs  <d> desc  <ctrl-y> agent[-]   %s", agentSt)
	d.header.SetText(line1 + "\n" + line2 + "\n" + line3)
}

func (d *demoApp) matches(parts ...string) bool {
	if d.filter == "" {
		return true
	}
	q := strings.ToLower(d.filter)
	for _, p := range parts {
		if strings.Contains(strings.ToLower(p), q) {
			return true
		}
	}
	return false
}

func (d *demoApp) setHeaderRow(cols []string) {
	for i, c := range cols {
		d.table.SetCell(0, i, tview.NewTableCell(c).
			SetTextColor(tcell.NewRGBColor(0xa8, 0xa8, 0xa8)).
			SetAttributes(tcell.AttrBold).
			SetSelectable(false))
	}
}

func (d *demoApp) renderTable() {
	d.table.Clear()
	row := 1
	switch d.view {
	case "pods":
		d.table.SetTitle(fmt.Sprintf(" pods(all) [%s] ", d.viewTitleSuffix()))
		d.setHeaderRow([]string{"CLUSTER", "NAMESPACE", "NAME", "READY", "STATUS", "RESTARTS", "CPU", "MEM", "NODE", "AGE"})
		for _, p := range demoPods {
			if d.faultsOnly && !p.Fault {
				continue
			}
			if !d.matches(p.Cluster, p.Namespace, p.Name, p.Status, p.Node) {
				continue
			}
			stColor := tcell.NewRGBColor(0x72, 0xb5, 0x8e)
			if p.Fault {
				stColor = tcell.NewRGBColor(0xe2, 0x58, 0x17)
			}
			vals := []string{p.Cluster, p.Namespace, p.Name, p.Ready, p.Status, p.Restarts, p.CPU, p.Mem, p.Node, p.Age}
			for col, v := range vals {
				cell := tview.NewTableCell(v).SetTextColor(tcell.NewRGBColor(0xe6, 0xe6, 0xe6))
				if col == 0 {
					cell.SetTextColor(tcell.NewRGBColor(0x7a, 0xa2, 0xcc))
				}
				if col == 4 {
					cell.SetTextColor(stColor)
				}
				d.table.SetCell(row, col, cell)
			}
			row++
		}
	case "deployments":
		d.table.SetTitle(fmt.Sprintf(" deployments(all) [%s] ", d.viewTitleSuffix()))
		d.setHeaderRow([]string{"CLUSTER", "NAMESPACE", "NAME", "READY", "UP-TO-DATE", "AVAILABLE", "IMAGE", "AGE"})
		for _, dp := range demoDeployments {
			if d.faultsOnly && !dp.Fault {
				continue
			}
			if !d.matches(dp.Cluster, dp.Namespace, dp.Name, dp.Image) {
				continue
			}
			vals := []string{dp.Cluster, dp.Namespace, dp.Name, dp.Ready, dp.UpToDate, dp.Available, dp.Image, dp.Age}
			for col, v := range vals {
				cell := tview.NewTableCell(v).SetTextColor(tcell.NewRGBColor(0xe6, 0xe6, 0xe6))
				if col == 0 {
					cell.SetTextColor(tcell.NewRGBColor(0x7a, 0xa2, 0xcc))
				}
				if dp.Fault && col == 3 {
					cell.SetTextColor(tcell.NewRGBColor(0xe2, 0x58, 0x17))
				}
				d.table.SetCell(row, col, cell)
			}
			row++
		}
	case "nodes":
		d.table.SetTitle(" nodes ")
		d.setHeaderRow([]string{"CLUSTER", "NAME", "STATUS", "ROLE", "GPUS", "CPU", "MEM", "VERSION", "AGE"})
		for _, n := range demoNodes {
			if !d.matches(n.Cluster, n.Name, n.Role, n.GPUs) {
				continue
			}
			vals := []string{n.Cluster, n.Name, n.Status, n.Role, n.GPUs, n.CPU, n.Mem, n.Version, n.Age}
			for col, v := range vals {
				cell := tview.NewTableCell(v).SetTextColor(tcell.NewRGBColor(0xe6, 0xe6, 0xe6))
				if col == 0 {
					cell.SetTextColor(tcell.NewRGBColor(0x7a, 0xa2, 0xcc))
				}
				if col == 4 && v != "0" {
					cell.SetTextColor(tcell.NewRGBColor(0x4f, 0xd1, 0xc5))
				}
				d.table.SetCell(row, col, cell)
			}
			row++
		}
	case "gpu":
		d.table.SetTitle(" gpu (fleet: 160 devices, 2 idle, 1 hot) ")
		d.setHeaderRow([]string{"CLUSTER", "NODE", "IDX", "MODEL", "UTIL", "MEM", "TEMP", "POWER", "POD", "DIAGNOSIS"})
		for _, g := range demoGPUs {
			if d.faultsOnly && !g.Fault {
				continue
			}
			if !d.matches(g.Cluster, g.Node, g.Model, g.Pod, g.Diagnosis) {
				continue
			}
			vals := []string{g.Cluster, g.Node, g.Index, g.Model, g.Util, g.MemUsed, g.Temp, g.Power, g.Pod, g.Diagnosis}
			for col, v := range vals {
				cell := tview.NewTableCell(v).SetTextColor(tcell.NewRGBColor(0xe6, 0xe6, 0xe6))
				if col == 0 {
					cell.SetTextColor(tcell.NewRGBColor(0x7a, 0xa2, 0xcc))
				}
				if col == 9 {
					if g.Fault {
						cell.SetTextColor(tcell.NewRGBColor(0xe2, 0x58, 0x17))
					} else {
						cell.SetTextColor(tcell.NewRGBColor(0x72, 0xb5, 0x8e))
					}
				}
				d.table.SetCell(row, col, cell)
			}
			row++
		}
	case "contexts":
		d.table.SetTitle(" contexts (5 configured, 4 reachable, 1 offline) ")
		d.setHeaderRow([]string{"CLUSTER", "REGION", "MODE", "STATUS", "NODES", "GPUS", "VERSION"})
		for _, c := range demoClusters {
			if d.faultsOnly && !c.Fault {
				continue
			}
			vals := []string{c.Name, c.Region, c.Mode, c.Status, c.Nodes, c.GPUs, c.Version}
			for col, v := range vals {
				cell := tview.NewTableCell(v).SetTextColor(tcell.NewRGBColor(0xe6, 0xe6, 0xe6))
				if col == 3 {
					if c.Fault {
						cell.SetTextColor(tcell.NewRGBColor(0xe2, 0x58, 0x17))
					} else {
						cell.SetTextColor(tcell.NewRGBColor(0x72, 0xb5, 0x8e))
					}
				}
				d.table.SetCell(row, col, cell)
			}
			row++
		}
	}
	if row > 1 {
		d.table.Select(1, 0)
	}
}

func (d *demoApp) viewTitleSuffix() string {
	if d.grouped {
		return "grouped"
	}
	return "5 clusters"
}

func (d *demoApp) showDetail(kind string) {
	r, _ := d.table.GetSelection()
	if r < 1 {
		return
	}
	cluster := d.table.GetCell(r, 0).Text
	name := d.table.GetCell(r, 2).Text
	d.detail.SetTitle(fmt.Sprintf(" %s %s@%s (Esc to close) ", kind, name, cluster))
	switch kind {
	case "logs":
		d.detail.SetText(fmt.Sprintf(
			"[#7aa2cc][%s][-] 2026-12-22T21:48:01Z INFO starting %s\n"+
				"[#7aa2cc][%s][-] 2026-12-22T21:48:02Z INFO connected to postgres-primary:5432\n"+
				"[#7aa2cc][%s][-] 2026-12-22T21:48:05Z WARN high tail latency p99=142ms\n"+
				"[#7aa2cc][%s][-] 2026-12-22T21:48:09Z INFO healthcheck OK (200)\n",
			cluster, name, cluster, cluster, cluster,
		))
	case "describe":
		d.detail.SetText(fmt.Sprintf(
			"[#4fd1c5]Name:[-]      %s\n[#4fd1c5]Cluster:[-]   %s\n[#4fd1c5]Status:[-]    %s\n[#4fd1c5]Events:[-]\n  Normal  Scheduled  Successfully assigned %s\n  Normal  Pulled     Container image already present on machine\n",
			name, cluster, d.table.GetCell(r, 4).Text, name,
		))
	case "yaml":
		d.detail.SetText(fmt.Sprintf(
			"[#7aa2cc]apiVersion:[-] v1\n[#7aa2cc]kind:[-] Pod\n[#7aa2cc]metadata:[-]\n  [#7aa2cc]name:[-] %s\n  [#7aa2cc]annotations:[-]\n    [#7aa2cc]scry.io/cluster:[-] %s\n",
			name, cluster,
		))
	}
	d.showingText = true
	d.rebuildBody()
}

func (d *demoApp) showHelp() {
	d.detail.SetTitle(" Help (Esc to close) ")
	d.detail.SetText(
		"[#4fd1c5::b]scry in-browser WASM demo[-]\n\n" +
			"  :pods / :po        Pods across all 5 clusters\n" +
			"  :deployments / :dp Deployments across clusters\n" +
			"  :nodes / :no       Nodes (including H100 & A100 GPU nodes)\n" +
			"  :gpu               GPU utilization, memory, temp, power, idle detection\n" +
			"  :ctx / :fleet      Cluster reachability & write modes\n" +
			"  /                  Filter rows\n" +
			"  Ctrl-Z             Toggle faults-only\n" +
			"  G                  Toggle fleet grouping\n" +
			"  l / d / y          Logs / Describe / YAML\n" +
			"  Ctrl-Y             Toggle built-in operator agent\n" +
			"  Esc                Close overlay or clear filter\n",
	)
	d.showingText = true
	d.rebuildBody()
}

func (d *demoApp) handleAgentPrompt(q string) {
	lq := strings.ToLower(q)
	var resp string
	switch {
	case strings.Contains(lq, "gpu") || strings.Contains(lq, "idle"):
		resp = "Found 2 idle H100 GPUs on [#7aa2cc]gpu-train-us[-] (`h100-node-03`, pod `ml-train/eval-notebook-idle-0`, 0% util for 9h) and 1 hot A100 on [#7aa2cc]gpu-infer-eu[-] (`a100-node-02`, 91°C). Run `:gpu` to inspect."
	case strings.Contains(lq, "crash") || strings.Contains(lq, "settlement"):
		resp = "`payments/settlement-worker-6b5f8-m7n2r` on [#7aa2cc]prod-use1[-] is in [#e25817]CrashLoopBackOff[-] (14 restarts). Deployment image drifted to `v1.9.3-rc1` vs `v1.9.2` on `prod-euw1`."
	default:
		resp = "Fleet summary: 4/5 clusters reachable (`edge-apse2` offline), 2 pod faults (`settlement-worker` CrashLoopBackOff on `prod-use1`, `embed-worker` OOMKilled on `gpu-infer-eu`), and 2 idle H100 GPUs on `gpu-train-us`."
	}
	cur := d.agentLog.GetText(false)
	d.agentLog.SetText(cur + fmt.Sprintf("\n[#ffffff::b]you:[-] %s\n[#4fd1c5::b]agent:[-] %s\n", q, resp))
	d.agentLog.ScrollToEnd()
}
