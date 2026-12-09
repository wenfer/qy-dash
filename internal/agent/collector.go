package agent

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"qy-dash/internal/model"
)

type prevSample struct {
	timestamp time.Time
	cpuIdle   uint64
	cpuTotal  uint64
	rxBytes   uint64
	txBytes   uint64
}

// staticInfo 是开机后就不会再变化的机器信息。
//
// 这些字段此前每 3 秒（心跳间隔）都重新读一遍文件：/proc/cpuinfo 在
// 64 核机器上约 100KB，/etc/os-release 与内核版本则是纯静态。
// 单个 Agent 每秒因此产生约 33KB 的无效 I/O，而机器重装之前
// 这些值不可能改变。
type staticInfo struct {
	hostName string
	os       string
	kernel   string
	cpuModel string
}

// xrayProbeInterval 是「已知 xray 进程不存在」时，重新完整探测的最小间隔。
//
// 快路径（已知 PID 仍存活）不受它限制，每 3 秒只读一个 comm 文件。
// 负缓存只覆盖 xray 已经停掉的情况：此时若仍每 3 秒 fork 两次服务管理器
// 并全量扫 /proc，是一台完全空闲的机器上最没必要的开销。
const xrayProbeInterval = 15 * time.Second

// Collector collects system resources natively on the VPS
type Collector struct {
	mu         sync.Mutex
	prevSample *prevSample

	// 静态信息只采集一次。
	staticOnce sync.Once
	static     staticInfo

	// xray 运行状态探测。
	xrayMu            sync.Mutex
	xrayPID           int       // 已确认存活的 xray 进程号，0 表示未知
	xrayRunning       bool      // 上一次完整探测的结论
	xrayLastProbe     time.Time // 上一次完整探测的时间
	xrayProbedOnce    bool
	singBoxPID        int
	singBoxRunning    bool
	singBoxLastProbe  time.Time
	singBoxProbedOnce bool

	// 代理核心流量缓存与节流
	proxyMu         sync.Mutex
	proxyProbedOnce bool
	proxyLastProbe  time.Time
	lastProxySent   uint64
	lastProxyRecv   uint64
	lastUserProxy   map[string]uint64

	// GPU 设备探测缓存（避免无 GPU 主机反复 fork）
	gpuMu         sync.Mutex
	nvidiaChecked bool
	nvidiaAvail   bool
	gpuLastCheck  time.Time

	// 细粒度硬件采集缓存（进程数 / 多磁盘分区 / 温度传感器 / 网卡与 IP）
	extraMu           sync.Mutex
	extraLastCheck    time.Time
	lastProcCount     int
	lastPartitions    []model.DiskPartitionInfo
	lastTemps         []model.TemperatureSensor
	netIfaceLastCheck time.Time
	lastNetIfaces     []model.NetInterfaceInfo

	connMu           sync.Mutex
	lastTCPConnCount int

	// 以下为可替换的外部依赖，仅测试使用。
	procRoot      string
	drmRoot       string
	osReleasePath string
	runCmd        func(name string, args ...string) ([]byte, error)
}

func NewCollector() *Collector {
	return &Collector{
		procRoot:      "/proc",
		drmRoot:       "/sys/class/drm",
		osReleasePath: "/etc/os-release",
	}
}

// Collect gathers real-time system metrics
func (c *Collector) Collect(serverID string) *model.ProbeStats {
	now := time.Now().UTC()
	stats := &model.ProbeStats{
		ServerID:     serverID,
		Timestamp:    now,
		SSHReachable: true, // Agent is running locally on the VPS
	}

	// Non-Linux platforms (macOS / Windows) use cross-platform gopsutil collector
	// unless a custom fake procRoot is injected by unit tests.
	if runtime.GOOS != "linux" && (c.procRoot == "" || c.procRoot == "/proc") {
		c.collectCrossPlatform(stats, now)
		return stats
	}

	c.collectStatic(stats)
	c.collectUptime(stats)
	c.collectLoadAvg(stats)
	c.collectCPUUsage(stats)
	c.collectMemory(stats)
	c.collectDisk(stats)
	c.collectNetwork(stats, now)
	c.collectTCPConns(stats)
	c.collectExtraHardware(stats)
	c.collectNetInterfaces(stats)
	c.collectGPU(stats)
	stats.XrayActive = c.xrayActive()
	singBox := c.singBoxActive()
	stats.SingBoxActive = &singBox
	c.collectProxyTraffic(stats)

	return stats
}

// procPath 把 /proc 下的相对路径解析成绝对路径。
// 走 procRoot 字段而非硬编码，是为了让测试能指向临时目录。
func (c *Collector) procPath(rel string) string {
	return filepath.Join(c.procRoot, rel)
}

// run 执行外部命令。nil 时退回 os/exec。
func (c *Collector) run(name string, args ...string) ([]byte, error) {
	if c.runCmd != nil {
		return c.runCmd(name, args...)
	}
	return exec.Command(name, args...).Output()
}

// collectStatic 填充开机后恒定的字段（主机名、系统、内核、CPU 型号）。
func (c *Collector) collectStatic(stats *model.ProbeStats) {
	c.staticOnce.Do(func() {
		hostName, _ := os.Hostname()
		c.static = staticInfo{
			hostName: hostName,
			os:       c.readOSRelease(),
			kernel:   c.readKernelVersion(),
			cpuModel: c.readCPUModel(),
		}
	})

	stats.HostName = c.static.hostName
	stats.Arch = runtime.GOARCH
	stats.CPUCores = runtime.NumCPU()
	stats.OS = c.static.os
	stats.Kernel = c.static.kernel
	stats.CPUModel = c.static.cpuModel
}

func (c *Collector) readOSRelease() string {
	name := ""
	if data, err := os.ReadFile(c.osReleasePath); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "PRETTY_NAME=") {
				name = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
				break
			}
			if name == "" && strings.HasPrefix(line, "NAME=") {
				name = strings.Trim(strings.TrimPrefix(line, "NAME="), `"`)
			}
		}
	}
	if name == "" {
		return runtime.GOOS
	}
	return name
}

func (c *Collector) readKernelVersion() string {
	if data, err := os.ReadFile(c.procPath("sys/kernel/osrelease")); err == nil {
		return strings.TrimSpace(string(data))
	}
	return runtime.Version()
}

// readCPUModel 取 /proc/cpuinfo 里第一条型号描述。
//
// 只取第一条匹配行，却为此付出整份文件的读取代价（64 核约 100KB）——
// 现已改为只随静态信息读一次。
func (c *Collector) readCPUModel() string {
	if data, err := os.ReadFile(c.procPath("cpuinfo")); err == nil {
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "model name") || strings.HasPrefix(line, "Hardware") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) == 2 {
					return strings.TrimSpace(parts[1])
				}
			}
		}
	}
	return fmt.Sprintf("%d Cores", runtime.NumCPU())
}

func (c *Collector) collectUptime(stats *model.ProbeStats) {
	if data, err := os.ReadFile(c.procPath("uptime")); err == nil {
		parts := strings.Fields(string(data))
		if len(parts) > 0 {
			if secs, err := strconv.ParseFloat(parts[0], 64); err == nil {
				stats.UptimeSeconds = uint64(secs)
			}
		}
	}
}

func (c *Collector) collectLoadAvg(stats *model.ProbeStats) {
	if data, err := os.ReadFile(c.procPath("loadavg")); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 3 {
			stats.Load1, _ = strconv.ParseFloat(fields[0], 64)
			stats.Load5, _ = strconv.ParseFloat(fields[1], 64)
			stats.Load15, _ = strconv.ParseFloat(fields[2], 64)
		}
	}
}

// collectCPUUsage 从 /proc/stat 的累计计数算两次采样之间的利用率。
// /proc/stat 每次心跳都在变，必须重读，因此与静态信息分开。
func (c *Collector) collectCPUUsage(stats *model.ProbeStats) {
	data, err := os.ReadFile(c.procPath("stat"))
	if err != nil {
		return
	}
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		fields := strings.Fields(line)[1:]
		if len(fields) >= 4 {
			var total uint64
			var idle uint64
			for i, f := range fields {
				val, _ := strconv.ParseUint(f, 10, 64)
				total += val
				if i == 3 { // idle field
					idle = val
				}
			}

			c.mu.Lock()
			if c.prevSample != nil && c.prevSample.cpuTotal > 0 && total > c.prevSample.cpuTotal {
				deltaTotal := total - c.prevSample.cpuTotal
				deltaIdle := idle - c.prevSample.cpuIdle
				if deltaTotal > 0 && deltaTotal >= deltaIdle {
					stats.CPUPercent = float64(deltaTotal-deltaIdle) / float64(deltaTotal) * 100.0
				}
			}
			if c.prevSample == nil {
				c.prevSample = &prevSample{}
			}
			c.prevSample.cpuIdle = idle
			c.prevSample.cpuTotal = total
			c.mu.Unlock()
		}
		break
	}
}

func (c *Collector) collectMemory(stats *model.ProbeStats) {
	data, err := os.ReadFile(c.procPath("meminfo"))
	if err != nil {
		return
	}

	var memTotal, memFree, memAvail, buffers, cached uint64
	var swapTotal, swapFree uint64

	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		val, _ := strconv.ParseUint(parts[1], 10, 64)
		valBytes := val * 1024 // convert kB to bytes

		switch parts[0] {
		case "MemTotal:":
			memTotal = valBytes
		case "MemFree:":
			memFree = valBytes
		case "MemAvailable:":
			memAvail = valBytes
		case "Buffers:":
			buffers = valBytes
		case "Cached:":
			cached = valBytes
		case "SwapTotal:":
			swapTotal = valBytes
		case "SwapFree:":
			swapFree = valBytes
		}
	}

	stats.MemTotal = memTotal
	if memAvail > 0 {
		stats.MemUsed = memTotal - memAvail
	} else if memTotal >= (memFree + buffers + cached) {
		stats.MemUsed = memTotal - memFree - buffers - cached
	}

	if stats.MemTotal > 0 {
		stats.MemPercent = float64(stats.MemUsed) / float64(stats.MemTotal) * 100.0
	}

	stats.SwapTotal = swapTotal
	if swapTotal >= swapFree {
		stats.SwapUsed = swapTotal - swapFree
	}
}

func (c *Collector) collectExtraHardware(stats *model.ProbeStats) {
	c.extraMu.Lock()
	defer c.extraMu.Unlock()

	now := time.Now()
	if !c.extraLastCheck.IsZero() && now.Sub(c.extraLastCheck) < 15*time.Second {
		stats.ProcessCount = c.lastProcCount
		stats.DiskPartitions = c.lastPartitions
		stats.Temperatures = c.lastTemps
		return
	}
	c.extraLastCheck = now

	// 1. Process count (count numeric directories under procRoot)
	if entries, err := os.ReadDir(c.procRoot); err == nil {
		cnt := 0
		for _, e := range entries {
			if e.IsDir() && len(e.Name()) > 0 && e.Name()[0] >= '0' && e.Name()[0] <= '9' {
				cnt++
			}
		}
		c.lastProcCount = cnt
		stats.ProcessCount = cnt
	}

	// 2. Temperature sensors (thermal_zone + hwmon, only on real Linux sysfs)
	if c.procRoot == "/proc" {
		temps := readLinuxTemperatures()
		c.lastTemps = temps
		stats.Temperatures = temps
	}
}

func readLinuxTemperatures() []model.TemperatureSensor {
	var temps []model.TemperatureSensor
	seen := make(map[string]bool)

	if zones, err := filepath.Glob("/sys/class/thermal/thermal_zone*"); err == nil {
		for _, z := range zones {
			raw, err := os.ReadFile(filepath.Join(z, "temp"))
			if err != nil {
				continue
			}
			milli, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
			if err != nil || milli <= 0 || milli > 150000 {
				continue
			}
			label := filepath.Base(z)
			if typeBytes, err := os.ReadFile(filepath.Join(z, "type")); err == nil {
				if t := strings.TrimSpace(string(typeBytes)); t != "" {
					label = t
				}
			}
			if !seen[label] {
				seen[label] = true
				temps = append(temps, model.TemperatureSensor{
					Name:        label,
					Temperature: milli / 1000.0,
				})
			}
		}
	}

	if hwmons, err := filepath.Glob("/sys/class/hwmon/hwmon*"); err == nil {
		for _, hw := range hwmons {
			hwName := filepath.Base(hw)
			if nb, err := os.ReadFile(filepath.Join(hw, "name")); err == nil {
				if s := strings.TrimSpace(string(nb)); s != "" {
					hwName = s
				}
			}
			inputs, _ := filepath.Glob(filepath.Join(hw, "temp*_input"))
			for _, inp := range inputs {
				raw, err := os.ReadFile(inp)
				if err != nil {
					continue
				}
				milli, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64)
				if err != nil || milli <= 0 || milli > 150000 {
					continue
				}
				label := hwName
				lblPath := strings.TrimSuffix(inp, "_input") + "_label"
				if lb, err := os.ReadFile(lblPath); err == nil {
					if s := strings.TrimSpace(string(lb)); s != "" {
						label = hwName + "/" + s
					}
				}
				if !seen[label] {
					seen[label] = true
					temps = append(temps, model.TemperatureSensor{
						Name:        label,
						Temperature: milli / 1000.0,
					})
				}
			}
		}
	}
	return temps
}

func splitLines(s string) []string {
	return strings.Split(s, "\n")
}

func splitFields(s string) []string {
	return strings.Fields(s)
}

func isVirtualFSType(fs string) bool {
	switch strings.ToLower(strings.TrimSpace(fs)) {
	case "proc", "sysfs", "tmpfs", "devtmpfs", "devpts", "cgroup", "cgroup2",
		"pstore", "securityfs", "debugfs", "tracefs", "hugetlbfs", "mqueue",
		"fusectl", "configfs", "binfmt_misc", "autofs", "efivarfs", "squashfs",
		"overlay", "nsfs", "rpc_pipefs", "devfs", "fdescfs",
		"iso9660", "udf", "ramfs", "bpf",
		"fuse.lxcfs", "fuse.gvfsd-fuse", "fuse.portal", "fuse.snapfuse":
		return true
	default:
		return false
	}
}

func isRealBlockDevice(dev, fsType string) bool {
	if strings.EqualFold(strings.TrimSpace(fsType), "zfs") {
		return strings.TrimSpace(dev) != ""
	}
	if !strings.HasPrefix(dev, "/dev/") {
		return false
	}
	for _, skip := range []string{"/dev/loop", "/dev/ram", "/dev/zram", "/dev/sr", "/dev/cdrom"} {
		if strings.HasPrefix(dev, skip) {
			return false
		}
	}
	return true
}

func isIgnoredMountPath(mount string) bool {
	for _, prefix := range []string{"/snap/", "/var/lib/docker/", "/var/lib/containerd/", "/run/docker/", "/run/containerd/"} {
		if mount == strings.TrimSuffix(prefix, "/") || strings.HasPrefix(mount, prefix) {
			return true
		}
	}
	return false
}

func isDarwinHelperMount(mount string) bool {
	switch mount {
	case "/System/Volumes/VM",
		"/System/Volumes/Preboot",
		"/System/Volumes/Update",
		"/System/Volumes/xarts",
		"/System/Volumes/iSCPreboot",
		"/System/Volumes/Hardware",
		"/System/Volumes/Recovery",
		"/private/var/vm",
		"/dev":
		return true
	}
	return strings.HasPrefix(mount, "/System/Volumes/Update/")
}

func unescapeMountPath(raw string) string {
	if !strings.ContainsRune(raw, '\\') {
		return raw
	}
	replacer := strings.NewReplacer(
		`\040`, " ",
		`\011`, "\t",
		`\012`, "\n",
		`\134`, `\`,
	)
	return replacer.Replace(raw)
}

// apfsContainerKey normalizes macOS APFS volume slice device paths such as
// "/dev/disk3s1s1" or "/dev/disk3s5" to their shared APFS container "/dev/disk3".
func apfsContainerKey(dev string) string {
	if !strings.HasPrefix(dev, "/dev/disk") {
		return dev
	}
	rest := strings.TrimPrefix(dev, "/dev/disk")
	if idx := strings.IndexByte(rest, 's'); idx > 0 {
		return "/dev/disk" + rest[:idx]
	}
	return dev
}

func diskMountPriority(mount string, isDarwin, isAPFS bool) int {
	if isDarwin && isAPFS {
		if mount == "/System/Volumes/Data" {
			return 0
		}
		if mount == "/" {
			return 1
		}
		return 2
	}
	if mount == "/" {
		return 0
	}
	return 1
}

func dedupeDiskPartitions(parts []model.DiskPartitionInfo, isDarwin bool) []model.DiskPartitionInfo {
	if len(parts) == 0 {
		return nil
	}
	type entry struct {
		idx  int
		prio int
		part model.DiskPartitionInfo
	}
	byKey := make(map[string]entry, len(parts))
	var order []string

	for _, p := range parts {
		if isDarwin && isDarwinHelperMount(p.MountPoint) {
			continue
		}
		if isIgnoredMountPath(p.MountPoint) {
			continue
		}
		isAPFS := strings.EqualFold(p.FSType, "apfs")
		isZFS := strings.EqualFold(p.FSType, "zfs")

		var key string
		switch {
		case isDarwin && isAPFS && p.Device != "":
			key = "apfs:" + apfsContainerKey(p.Device)
		case isZFS && p.Device != "":
			pool := strings.SplitN(p.Device, "/", 2)[0]
			key = "zfs:" + pool
		case p.Device != "":
			key = "dev:" + p.Device
		default:
			key = "mnt:" + p.MountPoint
		}

		prio := diskMountPriority(p.MountPoint, isDarwin, isAPFS)
		if existing, ok := byKey[key]; ok {
			if prio < existing.prio {
				byKey[key] = entry{idx: existing.idx, prio: prio, part: p}
			}
			continue
		}
		byKey[key] = entry{idx: len(order), prio: prio, part: p}
		order = append(order, key)
	}

	res := make([]model.DiskPartitionInfo, 0, len(order))
	for _, k := range order {
		res = append(res, byKey[k].part)
	}
	return res
}

func aggregateDiskUsage(parts []model.DiskPartitionInfo) (total, used uint64, percent float64) {
	for _, p := range parts {
		if p.Total == 0 {
			continue
		}
		total += p.Total
		used += p.Used
	}
	if total > 0 {
		percent = float64(used) / float64(total) * 100.0
	}
	return total, used, percent
}

func (c *Collector) collectNetwork(stats *model.ProbeStats, now time.Time) {
	data, err := os.ReadFile(c.procPath("net/dev"))
	if err != nil {
		return
	}

	var rxTotal, txTotal uint64
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.Contains(line, ":") {
			continue
		}
		parts := strings.SplitN(line, ":", 2)
		iface := strings.TrimSpace(parts[0])
		if model.IsVirtualNetInterface(iface) {
			continue
		}

		fields := strings.Fields(parts[1])
		if len(fields) >= 9 {
			rx, _ := strconv.ParseUint(fields[0], 10, 64)
			tx, _ := strconv.ParseUint(fields[8], 10, 64)
			rxTotal += rx
			txTotal += tx
		}
	}

	stats.NetTotalRecv = rxTotal
	stats.NetTotalSent = txTotal

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.prevSample != nil && !c.prevSample.timestamp.IsZero() {
		duration := now.Sub(c.prevSample.timestamp).Seconds()
		if duration > 0.1 {
			if rxTotal >= c.prevSample.rxBytes {
				stats.NetDownloadSpeed = uint64(float64(rxTotal-c.prevSample.rxBytes) / duration)
			}
			if txTotal >= c.prevSample.txBytes {
				stats.NetUploadSpeed = uint64(float64(txTotal-c.prevSample.txBytes) / duration)
			}
		}
	}

	if c.prevSample == nil {
		c.prevSample = &prevSample{}
	}
	c.prevSample.rxBytes = rxTotal
	c.prevSample.txBytes = txTotal
	c.prevSample.timestamp = now
}

func (c *Collector) collectTCPConns(stats *model.ProbeStats) {
	count := 0
	for _, name := range []string{"tcp", "tcp6"} {
		if data, err := os.ReadFile(c.procPath(filepath.Join("net", name))); err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) > 1 {
				count += len(lines) - 1 // minus header line
			}
		}
	}
	stats.TCPConnCount = count
	c.connMu.Lock()
	c.lastTCPConnCount = count
	c.connMu.Unlock()
}

// QuickActiveConnStats cheaply reads Linux /proc connection tables (TCP + UDP) and netfilter conntrack counters.
// Returns (activeConns, conntrackCount, conntrackMax), where activeConns = max(tcp+udp, conntrackCount).
func (c *Collector) QuickActiveConnStats() (activeConns int, conntrackCount int, conntrackMax int) {
	if c == nil {
		return 0, 0, 0
	}
	if runtime.GOOS != "linux" && (c.procRoot == "" || c.procRoot == "/proc") {
		c.connMu.Lock()
		n := c.lastTCPConnCount
		c.connMu.Unlock()
		return n, 0, 0
	}
	sockCount := 0
	for _, name := range []string{"tcp", "tcp6", "udp", "udp6"} {
		if data, err := os.ReadFile(c.procPath(filepath.Join("net", name))); err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) > 1 {
				sockCount += len(lines) - 1
			}
		}
	}
	if data, err := os.ReadFile(c.procPath(filepath.Join("sys", "net", "netfilter", "nf_conntrack_count"))); err == nil {
		if v, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && v >= 0 {
			conntrackCount = v
		}
	}
	if data, err := os.ReadFile(c.procPath(filepath.Join("sys", "net", "netfilter", "nf_conntrack_max"))); err == nil {
		if v, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && v > 0 {
			conntrackMax = v
		}
	}
	activeConns = sockCount
	if conntrackCount > activeConns {
		activeConns = conntrackCount
	}
	c.connMu.Lock()
	c.lastTCPConnCount = activeConns
	c.connMu.Unlock()
	return activeConns, conntrackCount, conntrackMax
}

// QuickTCPConnCount returns the current active connection estimate (including netfilter conntrack when present).
func (c *Collector) QuickTCPConnCount() int {
	active, _, _ := c.QuickActiveConnStats()
	return active
}

// xrayActive 判断 xray 是否在运行。
//
// 探测顺序按「代价从低到高」排列，与原实现（先 systemctl 后 /proc）相反：
//  1. 快路径：已知 PID 的进程仍存在 → 读一个 comm 文件即返回，不 fork；
//  2. 全量扫 /proc 找 comm=xray 的进程 → 找到则记住 PID；
//  3. 都失败才 fork systemctl / rc-service。
//
// 第 1 步让「xray 正在运行」这一常态退化成一次 4 字节的读操作，
// 这是 Agent 在绝大多数时间所处的状态。
//
// 三种判据的并集与原实现一致，只是顺序不同；systemctl 在容器 /
// 无 init 环境下不可靠，而 /proc 是内核直接提供的真实进程视图。
func (c *Collector) xrayActive() bool {
	c.xrayMu.Lock()
	defer c.xrayMu.Unlock()

	// 快路径：已知的 xray 进程还活着吗。
	if c.xrayPID > 0 {
		if c.procComm(c.xrayPID) == "xray" {
			return true
		}
		// 进程没了（退出、重启，或 PID 被别的程序复用）。
		// 这本身就是一次**状态变更**——上一轮的结论已经不可信，
		// 必须立即重新完整探测，不能拿负缓存糊弄过去。
		c.xrayPID = 0
		return c.probeXrayLocked()
	}

	// 没有已知 PID，且上一轮已确认未运行、还没到重试时间。
	// 此时机器上确实没有 xray，是纯负缓存，省下的正是那两次 fork。
	if c.xrayProbedOnce && !c.xrayRunning && time.Since(c.xrayLastProbe) < xrayProbeInterval {
		return false
	}
	return c.probeXrayLocked()
}

// probeXrayLocked 执行一次完整探测。调用方必须持有 xrayMu。
func (c *Collector) probeXrayLocked() bool {
	c.xrayProbedOnce = true
	c.xrayLastProbe = time.Now()

	active := c.probeXrayViaProc() || c.probeXrayViaServiceManager()
	c.xrayRunning = active
	return active
}

// probeXrayViaProc 全量扫描 /proc 查找 comm 为 xray 的进程。
// 找到时记住 PID，供后续心跳走快路径。
func (c *Collector) probeXrayViaProc() bool {
	entries, err := os.ReadDir(c.procRoot)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if len(name) == 0 || name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		if c.procComm(pid) == "xray" {
			c.xrayPID = pid
			return true
		}
	}
	return false
}

// probeXrayViaServiceManager 兜底问服务管理器。
// 这是三种判据里最贵的（两次 fork），只在 /proc 找不到进程时才走。
func (c *Collector) probeXrayViaServiceManager() bool {
	if out, err := c.run("systemctl", "is-active", "xray"); err == nil {
		if strings.TrimSpace(string(out)) == "active" {
			return true
		}
	}
	if _, err := c.run("rc-service", "xray", "status"); err == nil {
		return true
	}
	return false
}

func (c *Collector) singBoxActive() bool {
	c.xrayMu.Lock()
	defer c.xrayMu.Unlock()
	if c.singBoxPID > 0 {
		if c.procComm(c.singBoxPID) == "sing-box" {
			return true
		}
		c.singBoxPID = 0
	} else if c.singBoxProbedOnce && !c.singBoxRunning && time.Since(c.singBoxLastProbe) < xrayProbeInterval {
		return false
	}
	c.singBoxLastProbe, c.singBoxProbedOnce = time.Now(), true
	c.singBoxRunning = false
	entries, _ := os.ReadDir(c.procRoot)
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err == nil && c.procComm(pid) == "sing-box" {
			c.singBoxPID = pid
			c.singBoxRunning = true
			return true
		}
	}
	if out, err := c.run("systemctl", "is-active", "sing-box"); err == nil && strings.TrimSpace(string(out)) == "active" {
		c.singBoxRunning = true
	}
	if !c.singBoxRunning {
		_, err := c.run("rc-service", "sing-box", "status")
		c.singBoxRunning = err == nil
	}
	return c.singBoxRunning
}

func (c *Collector) procComm(pid int) string {
	data, err := os.ReadFile(c.procPath(filepath.Join(strconv.Itoa(pid), "comm")))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// collectProxyTraffic 从本地代理核心（Xray Stats API / Sing-box Clash API）提取真实累计出入站字节数。
func (c *Collector) collectProxyTraffic(stats *model.ProbeStats) {
	c.proxyMu.Lock()
	defer c.proxyMu.Unlock()

	// 节流：代理核心流量统计无需每 3 秒发起外部 CLI 调用，15 秒刷新一次即可；
	// 未到刷新时间时沿用上一次采得的值。
	now := time.Now()
	if c.proxyProbedOnce && now.Sub(c.proxyLastProbe) < 15*time.Second {
		stats.ProxyTotalSent = c.lastProxySent
		stats.ProxyTotalRecv = c.lastProxyRecv
		if c.lastUserProxy != nil {
			stats.UserProxyTraffic = make(map[string]uint64, len(c.lastUserProxy))
			for k, v := range c.lastUserProxy {
				stats.UserProxyTraffic[k] = v
			}
		}
		return
	}

	// 1. 优先尝试本地 Xray Stats API (查询 127.0.0.1:10085)
	if stats.XrayActive {
		// 在真正调用 CLI 之前，先快速握手确认 127.0.0.1:10085 是否开放
		// 避免未配置 api-in 或测试环境（fakeProc）下无意义的 fork 开销
		conn, err := net.DialTimeout("tcp", "127.0.0.1:10085", 25*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			c.proxyProbedOnce = true
			c.proxyLastProbe = now

			xrayBin := "/usr/local/bin/xray"
			if _, err := os.Stat(xrayBin); err != nil {
				if path, err := exec.LookPath("xray"); err == nil {
					xrayBin = path
				} else if _, err := os.Stat("/usr/bin/xray"); err == nil {
					xrayBin = "/usr/bin/xray"
				}
			}

			out, err := c.run(xrayBin, "api", "statsquery", "--server=127.0.0.1:10085")
			if err == nil && len(out) > 0 {
				var resp struct {
					Stat []struct {
						Name  string          `json:"name"`
						Value json.RawMessage `json:"value"`
					} `json:"stat"`
				}
				if json.Unmarshal(out, &resp) == nil && len(resp.Stat) > 0 {
					var up, down uint64
					userTraffic := make(map[string]uint64)
					for _, item := range resp.Stat {
						// 仅统计实际业务入站流量，排除 internal api 本身
						if strings.HasPrefix(item.Name, "inbound>>>") && !strings.Contains(item.Name, "api") {
							val := parseStatValue(item.Value)
							if strings.HasSuffix(item.Name, ">>>traffic>>>uplink") {
								up += val
							} else if strings.HasSuffix(item.Name, ">>>traffic>>>downlink") {
								down += val
							}
						} else if strings.HasPrefix(item.Name, "user>>>") {
							// 格式形如: user>>>sub_{output_id}>>>traffic>>>uplink | downlink
							parts := strings.Split(item.Name, ">>>")
							if len(parts) >= 4 && parts[2] == "traffic" {
								tag := parts[1]
								if strings.HasPrefix(tag, "sub_") {
									outID := strings.TrimPrefix(tag, "sub_")
									val := parseStatValue(item.Value)
									userTraffic[outID] += val
								}
							}
						}
					}
					if up > 0 || down > 0 || len(userTraffic) > 0 {
						stats.ProxyTotalSent = up
						stats.ProxyTotalRecv = down
						stats.UserProxyTraffic = userTraffic
						c.lastProxySent = up
						c.lastProxyRecv = down
						c.lastUserProxy = userTraffic
						return
					}
				}
			}
		}
	}

	// 2. 尝试本地 Sing-box Clash API (127.0.0.1:9090)
	if stats.SingBoxActive != nil && *stats.SingBoxActive {
		conn, err := net.DialTimeout("tcp", "127.0.0.1:9090", 25*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			c.proxyProbedOnce = true
			c.proxyLastProbe = now

			client := &http.Client{Timeout: 500 * time.Millisecond}
			resp, err := client.Get("http://127.0.0.1:9090/connections")
			if err == nil {
				defer func() {
					_, _ = io.Copy(io.Discard, resp.Body)
					_ = resp.Body.Close()
				}()
			}
			if err == nil && resp.StatusCode == http.StatusOK {
				var data struct {
					DownloadTotal uint64 `json:"downloadTotal"`
					UploadTotal   uint64 `json:"uploadTotal"`
					Connections   []struct {
						Upload   uint64 `json:"upload"`
						Download uint64 `json:"download"`
						Metadata struct {
							User string `json:"user"`
						} `json:"metadata"`
					} `json:"connections"`
				}
				if json.NewDecoder(resp.Body).Decode(&data) == nil {
					userTraffic := make(map[string]uint64)
					for _, conn := range data.Connections {
						u := conn.Metadata.User
						if strings.HasPrefix(u, "sub_") {
							outID := strings.TrimPrefix(u, "sub_")
							userTraffic[outID] += conn.Upload + conn.Download
						}
					}
					stats.ProxyTotalSent = data.UploadTotal
					stats.ProxyTotalRecv = data.DownloadTotal
					stats.UserProxyTraffic = userTraffic
					c.lastProxySent = data.UploadTotal
					c.lastProxyRecv = data.DownloadTotal
					c.lastUserProxy = userTraffic
					return
				}
			}
		}
	}

	// 保持前一次采得的值（若有）
	stats.ProxyTotalSent = c.lastProxySent
	stats.ProxyTotalRecv = c.lastProxyRecv
	if c.lastUserProxy != nil {
		stats.UserProxyTraffic = make(map[string]uint64, len(c.lastUserProxy))
		for k, v := range c.lastUserProxy {
			stats.UserProxyTraffic[k] = v
		}
	}
}

func parseStatValue(raw json.RawMessage) uint64 {
	var num uint64
	if json.Unmarshal(raw, &num) == nil {
		return num
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		val, _ := strconv.ParseUint(strings.TrimSpace(str), 10, 64)
		return val
	}
	val, _ := strconv.ParseUint(strings.Trim(string(raw), "\" \r\n\t"), 10, 64)
	return val
}

// MeasurePingLatency performs a fast TCP handshake to target server to measure latency
func MeasurePingLatency(targetHostPort string, timeout time.Duration) int64 {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", targetHostPort, timeout)
	if err != nil {
		return -1
	}
	_ = conn.Close()
	return time.Since(start).Milliseconds()
}

const gpuRediscoverInterval = 5 * time.Minute

func (c *Collector) collectGPU(stats *model.ProbeStats) {
	if gpus := c.collectNvidiaGPU(); len(gpus) > 0 {
		stats.GPUs = gpus
		return
	}
	if gpus := c.collectAMDGPUViaSysfs(); len(gpus) > 0 {
		stats.GPUs = gpus
	}
}

func (c *Collector) collectNvidiaGPU() []model.GPUInfo {
	c.gpuMu.Lock()
	now := time.Now()
	if !c.nvidiaChecked || (!c.nvidiaAvail && now.Sub(c.gpuLastCheck) >= gpuRediscoverInterval) {
		c.nvidiaChecked = true
		c.gpuLastCheck = now
		if c.runCmd != nil {
			// 测试模式下仅当伪造了 NVIDIA 驱动节点时才调用外部命令，保持无 GPU 测试零 fork
			_, err := os.Stat(c.procPath("driver/nvidia/version"))
			c.nvidiaAvail = err == nil
		} else {
			_, err := exec.LookPath("nvidia-smi")
			c.nvidiaAvail = err == nil
		}
	}
	avail := c.nvidiaAvail
	c.gpuMu.Unlock()

	if !avail {
		return nil
	}

	out, err := c.run(
		"nvidia-smi",
		"--query-gpu=index,name,utilization.gpu,memory.total,memory.used,temperature.gpu,power.draw",
		"--format=csv,noheader,nounits",
	)
	if err != nil || len(out) == 0 {
		return nil
	}
	return model.ParseNvidiaSMICSV(string(out))
}

func (c *Collector) collectAMDGPUViaSysfs() []model.GPUInfo {
	drmRoot := c.drmRoot
	if drmRoot == "" {
		if c.procRoot != "/proc" {
			return nil
		}
		drmRoot = "/sys/class/drm"
	}
	entries, err := os.ReadDir(drmRoot)
	if err != nil {
		return nil
	}

	var gpus []model.GPUInfo
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "card") || strings.Contains(name, "-") {
			continue
		}
		idxStr := strings.TrimPrefix(name, "card")
		idx, err := strconv.Atoi(idxStr)
		if err != nil {
			continue
		}
		devDir := filepath.Join(drmRoot, name, "device")
		vendorBytes, err := os.ReadFile(filepath.Join(devDir, "vendor"))
		if err != nil || !strings.EqualFold(strings.TrimSpace(string(vendorBytes)), "0x1002") {
			continue
		}

		usage := readUintOrFloatFile(filepath.Join(devDir, "gpu_busy_percent"))
		memTotal := uint64(readUintOrFloatFile(filepath.Join(devDir, "mem_info_vram_total")))
		memUsed := uint64(readUintOrFloatFile(filepath.Join(devDir, "mem_info_vram_used")))
		if memTotal == 0 && usage == 0 {
			continue
		}
		var memPct float64
		if memTotal > 0 {
			memPct = float64(memUsed) / float64(memTotal) * 100.0
		}

		gpuName := "AMD GPU"
		if prodBytes, err := os.ReadFile(filepath.Join(devDir, "product_name")); err == nil {
			if p := strings.TrimSpace(string(prodBytes)); p != "" {
				gpuName = p
			}
		}

		var temp, power float64
		if hwmons, err := os.ReadDir(filepath.Join(devDir, "hwmon")); err == nil && len(hwmons) > 0 {
			hwDir := filepath.Join(devDir, "hwmon", hwmons[0].Name())
			if t := readUintOrFloatFile(filepath.Join(hwDir, "temp1_input")); t > 0 {
				temp = t / 1000.0
			}
			if pw := readUintOrFloatFile(filepath.Join(hwDir, "power1_average")); pw > 0 {
				power = pw / 1_000_000.0
			}
		}

		gpus = append(gpus, model.GPUInfo{
			Index:       idx,
			Name:        gpuName,
			Vendor:      "AMD",
			Usage:       usage,
			MemTotal:    memTotal,
			MemUsed:     memUsed,
			MemPercent:  memPct,
			Temperature: temp,
			PowerDraw:   power,
		})
	}
	return gpus
}

func readUintOrFloatFile(path string) float64 {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(data)), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

func (c *Collector) collectNetInterfaces(stats *model.ProbeStats) {
	c.extraMu.Lock()
	defer c.extraMu.Unlock()

	now := time.Now()
	if !c.netIfaceLastCheck.IsZero() && now.Sub(c.netIfaceLastCheck) < 15*time.Second {
		stats.NetInterfaces = c.lastNetIfaces
		return
	}
	c.netIfaceLastCheck = now

	ifaces, err := net.Interfaces()
	if err != nil {
		stats.NetInterfaces = c.lastNetIfaces
		return
	}
	list := buildNetInterfaceInfos(ifaces, func(iface net.Interface) ([]net.Addr, error) {
		return iface.Addrs()
	})
	c.lastNetIfaces = list
	stats.NetInterfaces = list
}

func buildNetInterfaceInfos(ifaces []net.Interface, addrsFn func(net.Interface) ([]net.Addr, error)) []model.NetInterfaceInfo {
	if len(ifaces) == 0 {
		return nil
	}
	res := make([]model.NetInterfaceInfo, 0, len(ifaces))
	for _, iface := range ifaces {
		up := iface.Flags&net.FlagUp != 0
		loopback := iface.Flags&net.FlagLoopback != 0
		virtual := !loopback && model.IsVirtualNetInterface(iface.Name)
		mac := strings.TrimSpace(iface.HardwareAddr.String())

		var v4List, v6List []string
		seenV4 := make(map[string]struct{})
		seenV6 := make(map[string]struct{})
		if addrsFn != nil {
			if addrs, err := addrsFn(iface); err == nil {
				for _, addr := range addrs {
					ipNet, ok := addr.(*net.IPNet)
					if !ok || ipNet.IP == nil {
						continue
					}
					ones, _ := ipNet.Mask.Size()
					if v4 := ipNet.IP.To4(); v4 != nil {
						cidr := fmt.Sprintf("%s/%d", v4.String(), ones)
						if _, dup := seenV4[cidr]; !dup {
							seenV4[cidr] = struct{}{}
							v4List = append(v4List, cidr)
						}
					} else {
						cidr := fmt.Sprintf("%s/%d", ipNet.IP.String(), ones)
						if _, dup := seenV6[cidr]; !dup {
							seenV6[cidr] = struct{}{}
							v6List = append(v6List, cidr)
						}
					}
				}
			}
		}

		sort.Slice(v4List, func(i, j int) bool {
			ri, rj := cidrSortRank(v4List[i], true), cidrSortRank(v4List[j], true)
			if ri != rj {
				return ri < rj
			}
			return v4List[i] < v4List[j]
		})
		sort.Slice(v6List, func(i, j int) bool {
			ri, rj := cidrSortRank(v6List[i], false), cidrSortRank(v6List[j], false)
			if ri != rj {
				return ri < rj
			}
			return v6List[i] < v6List[j]
		})

		res = append(res, model.NetInterfaceInfo{
			Name:     iface.Name,
			MAC:      mac,
			Up:       up,
			Loopback: loopback,
			Virtual:  virtual,
			IPv4:     v4List,
			IPv6:     v6List,
		})
	}

	sort.Slice(res, func(i, j int) bool {
		ri, rj := netIfaceSortRank(res[i]), netIfaceSortRank(res[j])
		if ri != rj {
			return ri < rj
		}
		hasIPi := len(res[i].IPv4)+len(res[i].IPv6) > 0
		hasIPj := len(res[j].IPv4)+len(res[j].IPv6) > 0
		if hasIPi != hasIPj {
			return hasIPi
		}
		return res[i].Name < res[j].Name
	})
	return res
}

func netIfaceSortRank(info model.NetInterfaceInfo) int {
	if !info.Up {
		return 3
	}
	if info.Loopback {
		return 2
	}
	if info.Virtual {
		return 1
	}
	return 0
}

func cidrSortRank(cidr string, isV4 bool) int {
	ipStr := cidr
	if idx := strings.IndexByte(cidr, '/'); idx != -1 {
		ipStr = cidr[:idx]
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return 9
	}
	if isV4 {
		if ip.IsLinkLocalUnicast() {
			return 2
		}
		if ip.IsLoopback() {
			return 1
		}
		return 0
	}
	if ip.IsLoopback() {
		return 3
	}
	if ip.IsLinkLocalUnicast() {
		return 2
	}
	if ip.IsPrivate() {
		return 1
	}
	return 0
}
