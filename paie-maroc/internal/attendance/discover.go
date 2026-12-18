package attendance

import (
	"bytes"
	"context"
	"net"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultZKPort is the standalone ZKTeco TCP port.
const DefaultZKPort = 4370

const (
	discoverDialTimeout = 400 * time.Millisecond
	discoverHostTimeout = 2 * time.Second
	discoverWorkers     = 64
	// discoverMaxHosts bounds a scan (four /24 networks).
	discoverMaxHosts = 4 * 254

	zkCommandOptionsRead uint16 = 11
)

// DiscoveredDevice is a terminal found on the local network: it answered the
// ZKTeco connect handshake on Port.
type DiscoveredDevice struct {
	Host         string `json:"host"`
	Port         int    `json:"port"`
	SerialNumber string `json:"serialNumber"`
	Model        string `json:"model"`
	// Locked: the terminal asks for a communication key (not supported).
	Locked bool `json:"locked"`
}

// LocalScanTargets lists the other hosts of this computer's private IPv4
// networks: for each address, the hosts of its /24 that are also inside the
// interface's own subnet (a VPN /32 gives none). Point-to-point interfaces
// (VPN tunnels) are skipped. At most discoverMaxHosts.
func LocalScanTargets() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var own []*net.IPNet
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&(net.FlagLoopback|net.FlagPointToPoint) != 0 {
			continue
		}
		addresses, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, address := range addresses {
			network, ok := address.(*net.IPNet)
			if !ok {
				continue
			}
			if ip := network.IP.To4(); ip != nil && ip.IsPrivate() {
				own = append(own, &net.IPNet{IP: ip, Mask: network.Mask})
			}
		}
	}
	return scanTargets(own), nil
}

// scanTargets expands each address to the other hosts of its /24 that lie in
// its own subnet.
func scanTargets(own []*net.IPNet) []string {
	self := map[string]bool{}
	for _, network := range own {
		self[network.IP.String()] = true
	}
	subnet := func(network *net.IPNet) *net.IPNet {
		return &net.IPNet{IP: network.IP.Mask(network.Mask), Mask: network.Mask}
	}
	seen := map[string]bool{}
	var hosts []string
	for _, network := range own {
		ip := network.IP.To4()
		if ip == nil {
			continue
		}
		prefix := [3]byte{ip[0], ip[1], ip[2]}
		key := net.IP(prefix[:]).String()
		if seen[key] {
			continue
		}
		seen[key] = true
		inside := subnet(network)
		for last := 1; last <= 254; last++ {
			candidate := net.IPv4(prefix[0], prefix[1], prefix[2], byte(last))
			host := candidate.String()
			if self[host] || !inside.Contains(candidate) {
				continue
			}
			if len(hosts) >= discoverMaxHosts {
				return hosts
			}
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// Discover tries the ZKTeco handshake on port of every host (64 at a time)
// and returns the terminals that answered, sorted by address. Hosts with the
// port open that do not speak ZKTeco are left out. Read-only: connect, read
// two options, exit.
func Discover(ctx context.Context, hosts []string, port int, dialer ContextDialer) []DiscoveredDevice {
	if dialer == nil {
		dialer = &net.Dialer{Timeout: discoverDialTimeout}
	}
	jobs := make(chan string)
	var (
		mu    sync.Mutex
		found []DiscoveredDevice
		wg    sync.WaitGroup
	)
	for range discoverWorkers {
		wg.Go(func() {
			for host := range jobs {
				if device, ok := identifyZKDevice(ctx, host, port, dialer); ok {
					mu.Lock()
					found = append(found, device)
					mu.Unlock()
				}
			}
		})
	}
feed:
	for _, host := range hosts {
		select {
		case jobs <- host:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(found, func(i, j int) bool { return ipLess(found[i].Host, found[j].Host) })
	return found
}

func identifyZKDevice(ctx context.Context, host string, port int, dialer ContextDialer) (DiscoveredDevice, bool) {
	hostCtx, cancel := context.WithTimeout(ctx, discoverHostTimeout)
	defer cancel()
	device := DiscoveredDevice{Host: host, Port: port}
	client, err := dialZKDevice(hostCtx, Device{Host: host, Port: port}, dialer)
	if err != nil {
		// A terminal with a communication key still identifies itself.
		if strings.Contains(err.Error(), "clé de communication") {
			device.Locked = true
			return device, true
		}
		return device, false
	}
	defer client.close()
	client.timeout = discoverHostTimeout
	device.SerialNumber = client.readOption(hostCtx, "~SerialNumber")
	device.Model = client.readOption(hostCtx, "~DeviceName")
	return device, true
}

// readOption reads one "~Name" device option ("" when unanswered).
func (client *zkDeviceClient) readOption(ctx context.Context, name string) string {
	if err := client.send(ctx, zkCommandOptionsRead, append([]byte(name), 0)); err != nil {
		return ""
	}
	header, payload, err := client.readSmall(ctx, 256)
	if err != nil || (header.command != zkCommandAckOK && header.command != zkCommandAckData) {
		return ""
	}
	payload, _, _ = bytes.Cut(payload, []byte{0})
	_, value, ok := strings.Cut(string(payload), "=")
	if !ok {
		return ""
	}
	value = strings.TrimSpace(value)
	if len(value) > 64 {
		value = value[:64]
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, value)
}

func ipLess(a, b string) bool {
	ipA, ipB := net.ParseIP(a).To4(), net.ParseIP(b).To4()
	if ipA == nil || ipB == nil {
		return a < b
	}
	return bytes.Compare(ipA, ipB) < 0
}
