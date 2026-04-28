//go:build linux

package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type socketEntry struct {
	Protocol  string
	LocalIP   string
	LocalPort int
	State     string
	Inode     uint64
}

// TCP states from include/net/tcp_states.h
var tcpStates = map[string]string{
	"01": "ESTABLISHED",
	"02": "SYN_SENT",
	"03": "SYN_RECV",
	"04": "FIN_WAIT1",
	"05": "FIN_WAIT2",
	"06": "TIME_WAIT",
	"07": "CLOSE",
	"08": "CLOSE_WAIT",
	"09": "LAST_ACK",
	"0A": "LISTEN",
	"0B": "CLOSING",
	"0C": "NEW_SYN_RECV",
}

// FindProcessesOnPort returns processes bound to `port`. If port == 0, it
// returns every listening / bound socket the caller can see.
func FindProcessesOnPort(port int) ([]ProcessInfo, error) {
	var entries []socketEntry
	for _, src := range []struct{ path, proto string }{
		{"/proc/net/tcp", "tcp"},
		{"/proc/net/tcp6", "tcp6"},
		{"/proc/net/udp", "udp"},
		{"/proc/net/udp6", "udp6"},
	} {
		es, err := parseProcNet(src.path, src.proto)
		if err != nil {
			continue
		}
		entries = append(entries, es...)
	}

	var matched []socketEntry
	for _, e := range entries {
		if port == 0 || e.LocalPort == port {
			matched = append(matched, e)
		}
	}
	if len(matched) == 0 {
		return []ProcessInfo{}, nil
	}

	wantedInodes := map[uint64]bool{}
	for _, e := range matched {
		wantedInodes[e.Inode] = true
	}

	inodeToPIDs, err := buildInodePIDIndex(wantedInodes)
	if err != nil {
		return nil, err
	}

	btime := bootTime()
	clkTck := int64(100) // hard-coded: matches Linux on every platform we ship to

	seen := map[string]bool{}
	out := []ProcessInfo{}
	for _, e := range matched {
		pids := inodeToPIDs[e.Inode]
		if len(pids) == 0 {
			// Socket exists but no PID is reachable (e.g. owned by another user
			// and we lack CAP_SYS_PTRACE). Surface it anyway with PID=0.
			pids = []int{0}
		}
		for _, pid := range pids {
			key := fmt.Sprintf("%d|%s|%s|%d", pid, e.Protocol, e.LocalIP, e.LocalPort)
			if seen[key] {
				continue
			}
			seen[key] = true

			info := ProcessInfo{
				PID:      pid,
				Port:     e.LocalPort,
				Protocol: e.Protocol,
				Address:  e.LocalIP,
				State:    e.State,
			}
			if pid > 0 {
				fillProcessInfo(&info, pid, btime, clkTck)
			}
			out = append(out, info)
		}
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].Port != out[j].Port {
			return out[i].Port < out[j].Port
		}
		return out[i].PID < out[j].PID
	})
	return out, nil
}

func parseProcNet(path, proto string) ([]socketEntry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []socketEntry
	sc := bufio.NewScanner(f)
	first := true
	for sc.Scan() {
		if first {
			first = false
			continue
		}
		fields := strings.Fields(sc.Text())
		if len(fields) < 10 {
			continue
		}
		local := fields[1]
		colon := strings.IndexByte(local, ':')
		if colon < 0 {
			continue
		}
		portN, err := strconv.ParseInt(local[colon+1:], 16, 32)
		if err != nil {
			continue
		}
		state := fields[3]
		if name, ok := tcpStates[strings.ToUpper(state)]; ok {
			state = name
		}
		inode, _ := strconv.ParseUint(fields[9], 10, 64)
		out = append(out, socketEntry{
			Protocol:  proto,
			LocalIP:   parseHexIP(local[:colon]),
			LocalPort: int(portN),
			State:     state,
			Inode:     inode,
		})
	}
	return out, nil
}

// parseHexIP turns the hex IP encoding from /proc/net/{tcp,tcp6,...} into a
// printable address. IPv4 is 4 little-endian bytes; IPv6 is 4 little-endian
// 32-bit words.
func parseHexIP(h string) string {
	switch len(h) {
	case 8:
		b := make([]byte, 4)
		for i := 0; i < 4; i++ {
			v, _ := strconv.ParseUint(h[i*2:i*2+2], 16, 8)
			b[3-i] = byte(v)
		}
		return net.IPv4(b[0], b[1], b[2], b[3]).String()
	case 32:
		b := make([]byte, 16)
		for w := 0; w < 4; w++ {
			for i := 0; i < 4; i++ {
				v, _ := strconv.ParseUint(h[w*8+i*2:w*8+i*2+2], 16, 8)
				b[w*4+(3-i)] = byte(v)
			}
		}
		return net.IP(b).String()
	}
	return h
}

// buildInodePIDIndex walks /proc/<pid>/fd looking for socket inodes. Only
// inodes in `wanted` are recorded so the walk is cheap.
func buildInodePIDIndex(wanted map[uint64]bool) (map[uint64][]int, error) {
	dirs, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	out := map[uint64][]int{}
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(d.Name())
		if err != nil {
			continue
		}
		fdPath := fmt.Sprintf("/proc/%d/fd", pid)
		fds, err := os.ReadDir(fdPath)
		if err != nil {
			continue // permission denied for processes we don't own
		}
		for _, fd := range fds {
			link, err := os.Readlink(filepath.Join(fdPath, fd.Name()))
			if err != nil {
				continue
			}
			if !strings.HasPrefix(link, "socket:[") || !strings.HasSuffix(link, "]") {
				continue
			}
			ino, err := strconv.ParseUint(link[len("socket:["):len(link)-1], 10, 64)
			if err != nil {
				continue
			}
			if !wanted[ino] {
				continue
			}
			out[ino] = append(out[ino], pid)
		}
	}
	return out, nil
}

func fillProcessInfo(info *ProcessInfo, pid int, btime, clkTck int64) {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		raw := strings.TrimRight(string(b), "\x00")
		info.Cmdline = strings.ReplaceAll(raw, "\x00", " ")
		if info.Cmdline != "" {
			info.Command = filepath.Base(strings.SplitN(info.Cmdline, " ", 2)[0])
		}
	}
	if info.Command == "" {
		// kernel threads / no cmdline → fall back to /proc/PID/comm
		if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid)); err == nil {
			info.Command = strings.TrimSpace(string(b))
		}
	}
	if exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid)); err == nil {
		info.Exe = exe
	}
	if cwd, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid)); err == nil {
		info.Cwd = cwd
	}
	if st, err := os.Stat(fmt.Sprintf("/proc/%d", pid)); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok {
			info.UID = int(sys.Uid)
			if u, err := user.LookupId(strconv.Itoa(info.UID)); err == nil {
				info.User = u.Username
			} else {
				info.User = strconv.Itoa(info.UID)
			}
		}
	}
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid)); err == nil {
		// Format: "<pid> (<comm with possible spaces>) <state> ..." — comm can
		// contain ')' so we anchor on the LAST ')'.
		s := string(b)
		if rp := strings.LastIndex(s, ")"); rp >= 0 {
			rest := strings.Fields(s[rp+1:])
			// rest[0] = state; starttime is the 22nd whitespace-separated field
			// of the file overall, which is rest[19] here.
			if len(rest) >= 20 {
				if ticks, err := strconv.ParseInt(rest[19], 10, 64); err == nil && btime > 0 {
					info.StartedAt = btime + ticks/clkTck
					info.AgeSeconds = time.Now().Unix() - info.StartedAt
				}
			}
		}
	}
}

func bootTime() int64 {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "btime ") {
			v, _ := strconv.ParseInt(strings.TrimPrefix(line, "btime "), 10, 64)
			return v
		}
	}
	return 0
}
