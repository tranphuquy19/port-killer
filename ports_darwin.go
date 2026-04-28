//go:build darwin

package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FindProcessesOnPort uses lsof to enumerate sockets on macOS, then enriches
// matched rows with `ps` (age, cmdline) and a second `lsof` (cwd).
//
// Required tools (all ship with macOS): lsof, ps. No SDK or library.
func FindProcessesOnPort(port int) ([]ProcessInfo, error) {
	rows, err := lsofSockets()
	if err != nil {
		return nil, err
	}

	out := make([]ProcessInfo, 0, len(rows))
	for _, r := range rows {
		if port == 0 || r.Port == port {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		return out, nil
	}
	enrichDarwin(out)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].PID < out[j].PID
	})
	return out, nil
}

func lsofSockets() ([]ProcessInfo, error) {
	cmd := exec.Command("lsof", "-nP", "-iTCP", "-iUDP", "+c0")
	cmd.Env = append(os.Environ(), "LANG=C", "LC_ALL=C")
	out, err := cmd.Output()
	// lsof exits 1 when nothing matches; only treat as fatal if we got no output
	// and the executable itself was missing.
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("lsof: %w", err)
	}

	var rows []ProcessInfo
	sc := bufio.NewScanner(bytes.NewReader(out))
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		// Format:
		//   COMMAND   PID  USER  FD   TYPE   DEVICE  SIZE/OFF  NODE  NAME [(STATE)]
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		if err != nil {
			continue
		}
		ipver := fields[4] // IPv4 / IPv6
		proto := strings.ToLower(fields[7])
		if ipver == "IPv6" {
			proto += "6"
		}
		name := fields[8]
		state := ""
		if len(fields) >= 10 && strings.HasPrefix(fields[9], "(") && strings.HasSuffix(fields[9], ")") {
			state = strings.ToUpper(fields[9][1 : len(fields[9])-1])
		}
		// strip remote half of "local->remote"
		local := name
		if i := strings.Index(local, "->"); i >= 0 {
			local = local[:i]
		}
		addr, lp := splitAddrPort(local)
		if lp == 0 {
			continue
		}
		rows = append(rows, ProcessInfo{
			PID:      pid,
			Port:     lp,
			Protocol: proto,
			Address:  addr,
			State:    state,
			Command:  fields[0],
			User:     fields[2],
		})
	}
	return rows, sc.Err()
}

// splitAddrPort handles "*:3000", "127.0.0.1:3000", "[::1]:3000".
func splitAddrPort(s string) (string, int) {
	if strings.HasPrefix(s, "[") {
		end := strings.Index(s, "]")
		if end < 0 {
			return "", 0
		}
		addr := s[1:end]
		rest := s[end+1:]
		if !strings.HasPrefix(rest, ":") {
			return "", 0
		}
		p, _ := strconv.Atoi(rest[1:])
		return addr, p
	}
	i := strings.LastIndex(s, ":")
	if i < 0 {
		return "", 0
	}
	addr := s[:i]
	if addr == "*" {
		addr = ""
	}
	p, _ := strconv.Atoi(s[i+1:])
	return addr, p
}

type psRow struct {
	uid     int
	started int64
	cmdline string
}

func enrichDarwin(rows []ProcessInfo) {
	pids := map[int]bool{}
	for _, r := range rows {
		if r.PID > 0 {
			pids[r.PID] = true
		}
	}
	if len(pids) == 0 {
		return
	}
	pidList := make([]string, 0, len(pids))
	for p := range pids {
		pidList = append(pidList, strconv.Itoa(p))
	}
	pidArg := strings.Join(pidList, ",")

	psInfo := map[int]psRow{}
	psCmd := exec.Command("ps", "-ww", "-p", pidArg, "-o", "pid=,uid=,lstart=,command=")
	psCmd.Env = append(os.Environ(), "LANG=C", "LC_ALL=C")
	if out, err := psCmd.Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		for sc.Scan() {
			parts := strings.Fields(sc.Text())
			// Layout: pid uid <Mon Jan 2 15:04:05 2006> command...
			if len(parts) < 8 {
				continue
			}
			pid, err := strconv.Atoi(parts[0])
			if err != nil {
				continue
			}
			uid, _ := strconv.Atoi(parts[1])
			lstart := strings.Join(parts[2:7], " ")
			cmdline := strings.Join(parts[7:], " ")
			var started int64
			for _, layout := range []string{"Mon Jan _2 15:04:05 2006", "Mon Jan 2 15:04:05 2006"} {
				if t, err := time.ParseInLocation(layout, lstart, time.Local); err == nil {
					started = t.Unix()
					break
				}
			}
			psInfo[pid] = psRow{uid: uid, started: started, cmdline: cmdline}
		}
	}

	cwds := map[int]string{}
	exes := map[int]string{}
	cwdCmd := exec.Command("lsof", "-p", pidArg, "-d", "cwd,txt", "-Fpfn")
	cwdCmd.Env = append(os.Environ(), "LANG=C", "LC_ALL=C")
	if out, err := cwdCmd.Output(); err == nil {
		sc := bufio.NewScanner(bytes.NewReader(out))
		var curPID int
		var curFD string
		for sc.Scan() {
			line := sc.Text()
			if line == "" {
				continue
			}
			switch line[0] {
			case 'p':
				curPID, _ = strconv.Atoi(line[1:])
			case 'f':
				curFD = line[1:]
			case 'n':
				path := line[1:]
				switch curFD {
				case "cwd":
					cwds[curPID] = path
				case "txt":
					if _, ok := exes[curPID]; !ok {
						exes[curPID] = path
					}
				}
			}
		}
	}

	now := time.Now().Unix()
	for i := range rows {
		if d, ok := psInfo[rows[i].PID]; ok {
			rows[i].UID = d.uid
			rows[i].Cmdline = d.cmdline
			rows[i].StartedAt = d.started
			if d.started > 0 {
				rows[i].AgeSeconds = now - d.started
			}
		}
		if c, ok := cwds[rows[i].PID]; ok {
			rows[i].Cwd = c
		}
		if e, ok := exes[rows[i].PID]; ok {
			rows[i].Exe = e
		}
	}
}
