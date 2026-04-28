package main

import (
	"bufio"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

// ANSI escape codes — disabled if stdout is not a TTY.
type palette struct {
	reset, bold, dim                                string
	red, green, yellow, blue, magenta, cyan, white  string
	bgCyan, bgGreen, bgYellow, bgRed, bgGray, badge string
}

func newPalette(useColor bool) palette {
	if !useColor {
		return palette{}
	}
	return palette{
		reset: "\x1b[0m", bold: "\x1b[1m", dim: "\x1b[2m",
		red: "\x1b[31m", green: "\x1b[32m", yellow: "\x1b[33m",
		blue: "\x1b[34m", magenta: "\x1b[35m", cyan: "\x1b[36m", white: "\x1b[37m",
		bgCyan: "\x1b[46;30m", bgGreen: "\x1b[42;30m", bgYellow: "\x1b[43;30m",
		bgRed: "\x1b[41;97m", bgGray: "\x1b[100;97m",
		badge: "\x1b[7m", // reverse video
	}
}

func isTTY(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return (fi.Mode() & os.ModeCharDevice) != 0
}

func runInteractive() error {
	p := newPalette(isTTY(os.Stdout) && os.Getenv("NO_COLOR") == "")
	printBanner(p)

	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	for {
		fmt.Printf("%s%s›%s ", p.bold, p.cyan, p.reset)
		if !in.Scan() {
			fmt.Println()
			return nil
		}
		line := strings.TrimSpace(in.Text())
		if line == "" {
			continue
		}
		if !dispatch(line, p) {
			return nil
		}
	}
}

func printBanner(p palette) {
	bar := strings.Repeat("─", 42)
	fmt.Printf("%s┌%s┐%s\n", p.cyan, bar, p.reset)
	fmt.Printf("%s│%s   port-killer · interactive mode         %s│%s\n", p.cyan, p.bold+p.cyan, p.reset+p.cyan, p.reset)
	fmt.Printf("%s└%s┘%s\n", p.cyan, bar, p.reset)
	fmt.Printf("%stype %s'help'%s for commands · %s'q'%s to quit%s\n\n",
		p.dim, p.bold, p.reset+p.dim, p.bold, p.reset+p.dim, p.reset)
}

// dispatch returns false if the loop should exit.
func dispatch(line string, p palette) bool {
	args := strings.Fields(line)
	cmd := strings.ToLower(args[0])

	switch cmd {
	case "q", "quit", "exit":
		fmt.Printf("%sbye.%s\n", p.dim, p.reset)
		return false
	case "h", "help", "?":
		printHelp(p)
	case "clear", "cls":
		fmt.Print("\x1b[2J\x1b[H")
		printBanner(p)
	case "all":
		listAll(0, p)
	case "top":
		n := 10
		if len(args) > 1 {
			if v, err := strconv.Atoi(args[1]); err == nil && v > 0 {
				n = v
			}
		}
		topProcs(n, p)
	case "info":
		if len(args) < 2 {
			fmt.Printf("%susage: info <pid>%s\n", p.yellow, p.reset)
			return true
		}
		pid, err := strconv.Atoi(args[1])
		if err != nil {
			fmt.Printf("%snot a pid: %s%s\n", p.red, args[1], p.reset)
			return true
		}
		showInfo(pid, p)
	case "kill", "force":
		// kill <pid>           → SIGTERM
		// kill -9 <pid>        → SIGKILL
		// force <pid>          → SIGKILL
		force := cmd == "force"
		var pidStr string
		if len(args) >= 3 && args[1] == "-9" {
			force = true
			pidStr = args[2]
		} else if len(args) >= 2 {
			pidStr = args[1]
		} else {
			fmt.Printf("%susage: kill [-9] <pid>%s\n", p.yellow, p.reset)
			return true
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil {
			fmt.Printf("%snot a pid: %s%s\n", p.red, pidStr, p.reset)
			return true
		}
		killPID(pid, force, p)
	default:
		// Bare number → lookup that port.
		if port, err := strconv.Atoi(cmd); err == nil && port >= 0 && port <= 65535 {
			listAll(port, p)
		} else {
			fmt.Printf("%sunknown command: %s%s — try 'help'\n", p.red, line, p.reset)
		}
	}
	return true
}

func printHelp(p palette) {
	rows := [][2]string{
		{"<port>", "list processes bound to that port (e.g. 3000)"},
		{"all", "list every visible socket"},
		{"top [N]", "show top N processes by number of bound ports"},
		{"info <pid>", "detailed info about one process"},
		{"kill <pid>", "send SIGTERM"},
		{"kill -9 <pid>", "send SIGKILL"},
		{"force <pid>", "alias for kill -9"},
		{"clear", "clear the screen"},
		{"help", "show this help"},
		{"quit", "exit"},
	}
	fmt.Printf("%scommands:%s\n", p.bold, p.reset)
	for _, r := range rows {
		fmt.Printf("  %s%-16s%s %s%s%s\n", p.cyan, r[0], p.reset, p.dim, r[1], p.reset)
	}
	fmt.Println()
}

func listAll(port int, p palette) {
	procs, err := FindProcessesOnPort(port)
	if err != nil {
		fmt.Printf("%serror: %v%s\n", p.red, err, p.reset)
		return
	}
	if len(procs) == 0 {
		if port > 0 {
			fmt.Printf("%snothing on port %d%s\n", p.dim, port, p.reset)
		} else {
			fmt.Printf("%sno sockets visible%s\n", p.dim, p.reset)
		}
		return
	}
	renderTable(procs, p)
}

func renderTable(procs []ProcessInfo, p palette) {
	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	header := fmt.Sprintf("%sPID\tUSER\tCOMMAND\tPORT\tPROTO\tSTATE\tAGE\tCWD%s",
		p.bold+p.dim, p.reset)
	fmt.Fprintln(tw, header)
	for _, pr := range procs {
		pid := strconv.Itoa(pr.PID)
		if pr.PID == 0 {
			pid = "—"
		}
		fmt.Fprintf(tw, "%s%s%s\t%s\t%s%s%s\t%s%d%s\t%s\t%s\t%s\t%s\n",
			p.bold, pid, p.reset,
			truncate(pr.User, 10),
			p.cyan, truncate(pr.Command, 18), p.reset,
			p.bold, pr.Port, p.reset,
			pr.Protocol,
			colorState(pr.State, p),
			fmtAge(pr.AgeSeconds),
			p.dim+truncate(pr.Cwd, 50)+p.reset,
		)
	}
	_ = tw.Flush()
	fmt.Printf("\n%s%d row(s)%s\n\n", p.dim, len(procs), p.reset)
}

func showInfo(pid int, p palette) {
	procs, _ := FindProcessesOnPort(0)
	var match []ProcessInfo
	for _, pr := range procs {
		if pr.PID == pid {
			match = append(match, pr)
		}
	}
	if len(match) == 0 {
		fmt.Printf("%spid %d has no visible sockets (or doesn't exist)%s\n", p.yellow, pid, p.reset)
		return
	}
	first := match[0]
	field := func(label, value string) {
		if value == "" {
			value = "—"
		}
		fmt.Printf("  %s%-10s%s %s\n", p.dim, label+":", p.reset, value)
	}
	fmt.Printf("\n%s%spid %d%s — %s%s%s\n",
		p.bold, p.cyan, pid, p.reset, p.bold, first.Command, p.reset)
	field("user", first.User)
	field("exe", first.Exe)
	field("cwd", first.Cwd)
	field("started", fmtTimeFromEpoch(first.StartedAt))
	field("age", fmtAge(first.AgeSeconds))
	field("cmdline", first.Cmdline)
	fmt.Printf("  %ssockets:%s\n", p.dim, p.reset)
	for _, m := range match {
		fmt.Printf("    %s%s%s  %s:%d  %s\n",
			p.cyan, m.Protocol, p.reset,
			m.Address, m.Port,
			colorState(m.State, p))
	}
	fmt.Println()
}

func topProcs(n int, p palette) {
	procs, err := FindProcessesOnPort(0)
	if err != nil {
		fmt.Printf("%serror: %v%s\n", p.red, err, p.reset)
		return
	}
	type entry struct {
		pid   int
		cmd   string
		user  string
		ports map[int]bool
	}
	byPID := map[int]*entry{}
	for _, pr := range procs {
		if pr.PID == 0 {
			continue
		}
		e := byPID[pr.PID]
		if e == nil {
			e = &entry{pid: pr.PID, cmd: pr.Command, user: pr.User, ports: map[int]bool{}}
			byPID[pr.PID] = e
		}
		e.ports[pr.Port] = true
	}
	all := make([]*entry, 0, len(byPID))
	for _, e := range byPID {
		all = append(all, e)
	}
	sort.Slice(all, func(i, j int) bool { return len(all[i].ports) > len(all[j].ports) })
	if len(all) > n {
		all = all[:n]
	}

	tw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "%sRANK\tPID\tUSER\tCOMMAND\tPORTS%s\n", p.bold+p.dim, p.reset)
	for i, e := range all {
		ps := make([]int, 0, len(e.ports))
		for port := range e.ports {
			ps = append(ps, port)
		}
		sort.Ints(ps)
		strs := make([]string, len(ps))
		for k, v := range ps {
			strs[k] = strconv.Itoa(v)
		}
		rank := fmt.Sprintf("#%d", i+1)
		fmt.Fprintf(tw, "%s%s%s\t%s%d%s\t%s\t%s%s%s\t%s\n",
			p.bold+p.yellow, rank, p.reset,
			p.bold, e.pid, p.reset,
			truncate(e.user, 10),
			p.cyan, truncate(e.cmd, 22), p.reset,
			strings.Join(strs, ", "),
		)
	}
	_ = tw.Flush()
	fmt.Println()
}

func killPID(pid int, force bool, p palette) {
	if pid <= 1 {
		fmt.Printf("%srefusing to signal pid %d%s\n", p.red, pid, p.reset)
		return
	}
	name := SignalName(force)
	if err := KillPID(pid, force); err != nil {
		fmt.Printf("%skill %d: %v%s\n", p.red, pid, err, p.reset)
		return
	}
	fmt.Printf("%s✓%s sent %s%s%s to pid %s%d%s\n",
		p.green, p.reset,
		p.bold, name, p.reset,
		p.bold, pid, p.reset)
}

// --- helpers ---

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}

func fmtAge(secs int64) string {
	if secs <= 0 {
		return "—"
	}
	if secs < 60 {
		return fmt.Sprintf("%ds", secs)
	}
	if secs < 3600 {
		return fmt.Sprintf("%dm%ds", secs/60, secs%60)
	}
	if secs < 86400 {
		return fmt.Sprintf("%dh%dm", secs/3600, (secs%3600)/60)
	}
	return fmt.Sprintf("%dd%dh", secs/86400, (secs%86400)/3600)
}

func fmtTimeFromEpoch(epoch int64) string {
	if epoch == 0 {
		return ""
	}
	return time.Unix(epoch, 0).Format("2006-01-02 15:04:05")
}

func colorState(state string, p palette) string {
	switch state {
	case "LISTEN":
		return p.green + state + p.reset
	case "ESTABLISHED":
		return p.cyan + state + p.reset
	case "TIME_WAIT", "CLOSE_WAIT", "FIN_WAIT1", "FIN_WAIT2":
		return p.yellow + state + p.reset
	case "CLOSE", "CLOSING", "LAST_ACK":
		return p.red + state + p.reset
	default:
		return p.dim + state + p.reset
	}
}
