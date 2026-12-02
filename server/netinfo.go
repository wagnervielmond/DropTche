package server

import (
	"net"
	"os"
	"sort"
	"strings"
)

// NetInfo holds local network discovery addresses for the DropTche server.
type NetInfo struct {
	Hostname string   `json:"hostname"`
	MDNSUrl  string   `json:"mdnsUrl"`
	URLs     []string `json:"urls"`
	Port     int      `json:"port"`
}

// GetNetInfo discovers local IPv4 LAN addresses and the mDNS .local hostname.
func GetNetInfo(port int) NetInfo {
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "droptche"
	}
	// Strip .local if already present
	cleanHost := strings.TrimSuffix(hostname, ".local")
	mdns := formatURL(cleanHost+".local", port)

	ips := listLANIPv4()
	urls := make([]string, 0, len(ips))
	for _, ip := range ips {
		urls = append(urls, formatURL(ip, port))
	}

	return NetInfo{
		Hostname: cleanHost,
		MDNSUrl:  mdns,
		URLs:     urls,
		Port:     port,
	}
}

func formatURL(host string, port int) string {
	if port == 80 {
		return "http://" + host
	}
	return "http://" + net.JoinHostPort(host, itoa(port))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func listLANIPv4() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}

	type candidate struct {
		ip       string
		priority int
	}
	var cands []candidate

	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nameLower := strings.ToLower(iface.Name)
		// Deprioritize common virtual adapters (Docker, WSL, VMware, VirtualBox, Tailscale)
		isVirtual := strings.Contains(nameLower, "vethernet") ||
			strings.Contains(nameLower, "docker") ||
			strings.Contains(nameLower, "vmware") ||
			strings.Contains(nameLower, "vbox") ||
			strings.Contains(nameLower, "tailscale") ||
			strings.Contains(nameLower, "utun") ||
			strings.Contains(nameLower, "tun")

		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil || ip.IsLoopback() {
				continue
			}
			ip4 := ip.To4()
			if ip4 == nil {
				continue
			}
			// Skip link-local 169.254.x.x
			if ip4[0] == 169 && ip4[1] == 254 {
				continue
			}

			prio := 3
			if !isVirtual {
				if ip4[0] == 192 && ip4[1] == 168 {
					prio = 0
				} else if ip4[0] == 10 {
					prio = 1
				} else if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
					prio = 2
				}
			} else {
				prio = 10
			}
			cands = append(cands, candidate{ip: ip4.String(), priority: prio})
		}
	}

	sort.SliceStable(cands, func(i, j int) bool {
		return cands[i].priority < cands[j].priority
	})

	out := make([]string, 0, len(cands))
	seen := make(map[string]bool, len(cands))
	for _, c := range cands {
		if !seen[c.ip] {
			seen[c.ip] = true
			out = append(out, c.ip)
		}
	}
	return out
}
