package attendance

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
)

// mapDialer sends each fake host to a local listener; unknown hosts are refused.
type mapDialer map[string]string

func (d mapDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, _, _ := net.SplitHostPort(address)
	target, ok := d[host]
	if !ok {
		return nil, errors.New("connection refused")
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, target)
}

func listenTest(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				serve(connection)
			}()
		}
	}()
	return listener.Addr().String()
}

// fakeTerminal answers connect, the two options and exit like a ZKTeco terminal.
func fakeTerminal(connection net.Conn) {
	options := 0
	for {
		command, replyID, err := readTestZKPacket(connection)
		if err != nil || command == zkCommandExit {
			return
		}
		var payload []byte
		if command == zkCommandOptionsRead {
			// Asked in order: serial number, then device name.
			payload = []byte("~SerialNumber=CKJX201960123\x00")
			if options++; options == 2 {
				payload = []byte("~DeviceName=MB10-VL\x00")
			}
		}
		if err := writeTestZKPacket(connection, zkCommandAckOK, 9, replyID, payload); err != nil {
			return
		}
	}
}

func TestDiscoverFindsTerminalsAndSkipsOtherServices(t *testing.T) {
	terminal := listenTest(t, fakeTerminal)
	locked := listenTest(t, func(connection net.Conn) {
		_, replyID, err := readTestZKPacket(connection)
		if err == nil {
			_ = writeTestZKPacket(connection, zkCommandAckUnauthorized, 0, replyID, nil)
		}
	})
	// Port open, not ZKTeco: answers with text and closes.
	other := listenTest(t, func(connection net.Conn) {
		_, _ = connection.Write([]byte("HTTP/1.1 400 Bad Request\r\n\r\n"))
	})
	dialer := mapDialer{"192.168.1.40": terminal, "192.168.1.7": locked, "192.168.1.20": other}
	hosts := []string{"192.168.1.40", "192.168.1.20", "192.168.1.7", "192.168.1.99"}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	found := Discover(ctx, hosts, DefaultZKPort, dialer)
	if len(found) != 2 {
		t.Fatalf("found %+v, want the terminal and the locked one", found)
	}
	if found[0].Host != "192.168.1.7" || !found[0].Locked {
		t.Fatalf("first = %+v, want locked 192.168.1.7 (sorted by address)", found[0])
	}
	got := found[1]
	if got.Host != "192.168.1.40" || got.Port != DefaultZKPort || got.Locked {
		t.Fatalf("terminal = %+v", got)
	}
	if got.SerialNumber != "CKJX201960123" || got.Model != "MB10-VL" {
		t.Fatalf("options = %q / %q", got.SerialNumber, got.Model)
	}
}

func TestDiscoverStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	hosts := make([]string, 500)
	for i := range hosts {
		hosts[i] = "10.0.0.1"
	}
	if found := Discover(ctx, hosts, DefaultZKPort, mapDialer{}); len(found) != 0 {
		t.Fatalf("found %+v after cancel", found)
	}
}

func ipNet(t *testing.T, cidr string) *net.IPNet {
	t.Helper()
	ip, network, err := net.ParseCIDR(cidr)
	if err != nil {
		t.Fatal(err)
	}
	return &net.IPNet{IP: ip.To4(), Mask: network.Mask}
}

func TestScanTargetsCoverTheLocalSlash24WithoutSelf(t *testing.T) {
	hosts := scanTargets([]*net.IPNet{ipNet(t, "192.168.1.10/24"), ipNet(t, "192.168.1.11/24")})
	if len(hosts) != 252 {
		t.Fatalf("%d hosts, want 252 (one /24 minus the two own addresses)", len(hosts))
	}
	for _, host := range hosts {
		if host == "192.168.1.10" || host == "192.168.1.11" || !strings.HasPrefix(host, "192.168.1.") {
			t.Fatalf("unexpected host %s", host)
		}
	}
	many := []*net.IPNet{}
	for i := range 8 {
		many = append(many, ipNet(t, net.IPv4(10, 0, byte(i), 5).String()+"/24"))
	}
	if got := len(scanTargets(many)); got != discoverMaxHosts {
		t.Fatalf("%d hosts, want the %d cap", got, discoverMaxHosts)
	}
}

func TestScanTargetsStayInsideTheInterfaceSubnet(t *testing.T) {
	// A VPN address (/32) scans nothing; a /26 scans only its 64 addresses.
	if hosts := scanTargets([]*net.IPNet{ipNet(t, "10.8.0.5/32")}); len(hosts) != 0 {
		t.Fatalf("VPN /32 scanned %d hosts", len(hosts))
	}
	hosts := scanTargets([]*net.IPNet{ipNet(t, "192.168.5.70/26")})
	if len(hosts) != 63 || hosts[0] != "192.168.5.64" || hosts[len(hosts)-1] != "192.168.5.127" {
		t.Fatalf("/26 scanned %d hosts (%v … %v)", len(hosts), hosts[0], hosts[len(hosts)-1])
	}
	// A /16 still scans only the own /24.
	if hosts := scanTargets([]*net.IPNet{ipNet(t, "172.16.3.9/16")}); len(hosts) != 253 {
		t.Fatalf("/16 scanned %d hosts, want the own /24 minus self", len(hosts))
	}
}
