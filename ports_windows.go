//go:build windows

package main

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

// FindProcessesOnPort uses three Windows tools that ship with every install:
//   - netstat -ano   → (proto, local, state, pid)
//   - tasklist /FO CSV /NH /V → (image, pid, user)
//   - wmic process … /format:list → (cmdline, exe, started)
//
// Cwd isn't exposed without admin / extra calls, so it's left empty.
func FindProcessesOnPort(port int) ([]ProcessInfo, error) {
	rows, err := netstatRows()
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
	enrichWindows(out)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].PID < out[j].PID
	})
	return out, nil
}

func netstatRows() ([]ProcessInfo, error) {
	out, err := exec.Command("netstat", "-ano").Output()
	if err != nil {
		return nil, fmt.Errorf("netstat: %w", err)
	}
	var rows []ProcessInfo
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "Active") || strings.HasPrefix(line, "Proto") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		proto := strings.ToLower(fields[0])
		if proto != "tcp" && proto != "udp" {
			continue
		}
		local := fields[1]
		state := ""
		var pidStr string
		if proto == "tcp" {
			if len(fields) < 5 {
				continue
			}
			state = strings.ToUpper(fields[3])
			if state == "LISTENING" {
				state = "LISTEN"
			}
			pidStr = fields[4]
		} else {
			pidStr = fields[3]
		}
		pid, err := strconv.Atoi(pidStr)
		if err != nil {
			continue
		}
		addr, port := splitAddrPort(local)
		if port == 0 {
			continue
		}
		// Distinguish v4/v6 by whether the local addr was bracketed.
		if strings.HasPrefix(local, "[") {
			proto += "6"
		}
		rows = append(rows, ProcessInfo{
			PID:      pid,
			Port:     port,
			Protocol: proto,
			Address:  addr,
			State:    state,
		})
	}
	return rows, sc.Err()
}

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
	if addr == "*" || addr == "0.0.0.0" {
		// keep as-is; UI knows how to format
	}
	p, _ := strconv.Atoi(s[i+1:])
	return addr, p
}

func enrichWindows(rows []ProcessInfo) {
	pids := map[int]bool{}
	for _, r := range rows {
		if r.PID > 0 {
			pids[r.PID] = true
		}
	}
	if len(pids) == 0 {
		return
	}

	// 1) tasklist for image name + user.
	type tk struct{ image, user string }
	tlInfo := map[int]tk{}
	tlCmd := exec.Command("tasklist", "/FO", "CSV", "/NH", "/V")
	if tlOut, err := tlCmd.Output(); err == nil {
		r := csv.NewReader(bytes.NewReader(tlOut))
		r.FieldsPerRecord = -1
		for {
			rec, err := r.Read()
			if err != nil {
				break
			}
			if len(rec) < 7 {
				continue
			}
			pid, err := strconv.Atoi(rec[1])
			if err != nil {
				continue
			}
			image := rec[0]
			image = strings.TrimSuffix(image, ".exe")
			tlInfo[pid] = tk{image: image, user: rec[6]}
		}
	}

	// 2) wmic for cmdline + exe + creation time. wmic is being deprecated
	//    but still ships on most Windows hosts; tolerate its absence.
	wmInfo := map[int]wmRow{}
	if len(pids) > 0 {
		clauses := make([]string, 0, len(pids))
		for p := range pids {
			clauses = append(clauses, fmt.Sprintf("ProcessId=%d", p))
		}
		where := "(" + strings.Join(clauses, " OR ") + ")"
		args := []string{"process", "where", where, "get", "ProcessId,CommandLine,ExecutablePath,CreationDate", "/format:list"}
		if wOut, err := exec.Command("wmic", args...).Output(); err == nil {
			parseWmicList(decodeMaybeUTF16(wOut), wmInfo)
		}
	}

	for i := range rows {
		if t, ok := tlInfo[rows[i].PID]; ok {
			rows[i].Command = t.image
			rows[i].User = t.user
		}
		if w, ok := wmInfo[rows[i].PID]; ok {
			rows[i].Cmdline = w.cmdline
			rows[i].Exe = w.exe
			rows[i].StartedAt = w.started
			if w.started > 0 {
				rows[i].AgeSeconds = time.Now().Unix() - w.started
			}
		}
	}
}

type wmRow struct {
	cmdline string
	exe     string
	started int64
}

func parseWmicList(text string, out map[int]wmRow) {
	// Records are blank-line separated; lines look like Key=Value.
	cur := map[string]string{}
	flush := func() {
		if len(cur) == 0 {
			return
		}
		pid, err := strconv.Atoi(strings.TrimSpace(cur["ProcessId"]))
		if err != nil {
			cur = map[string]string{}
			return
		}
		out[pid] = wmRow{
			cmdline: strings.TrimSpace(cur["CommandLine"]),
			exe:     strings.TrimSpace(cur["ExecutablePath"]),
			started: parseWmicTime(strings.TrimSpace(cur["CreationDate"])),
		}
		cur = map[string]string{}
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			flush()
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			cur[line[:i]] = line[i+1:]
		}
	}
	flush()
}

// parseWmicTime parses CIM datetime strings like "20260428184314.123456+000".
func parseWmicTime(s string) int64 {
	if len(s) < 14 {
		return 0
	}
	t, err := time.ParseInLocation("20060102150405", s[:14], time.Local)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// decodeMaybeUTF16 decodes a UTF-16 LE byte stream (with BOM) to UTF-8;
// otherwise returns the input as a string. wmic in cmd.exe sometimes
// emits UTF-16, which would otherwise mangle our key=value parser.
func decodeMaybeUTF16(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u16 := make([]uint16, 0, (len(b)-2)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u16 = append(u16, uint16(b[i])|uint16(b[i+1])<<8)
		}
		return string(utf16.Decode(u16))
	}
	return string(b)
}
