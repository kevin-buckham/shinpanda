package sync

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kevin-buckham/shinpanda/internal/core"
)

const (
	mdnsMulticastAddr = "224.0.0.251:5353"
	mdnsServiceType   = "_shinpanda._tcp.local."
)

// MDNSService describes one Shinpanda hub discovered on the local LAN via mDNS.
type MDNSService struct {
	TournamentID   core.EntityID `json:"tournament_id"`
	TournamentName string        `json:"tournament_name"`
	Host           string        `json:"host"`
	Port           int           `json:"port"`
	AuthorityRev   string        `json:"authority_rev,omitempty"`
}

// MDNSAnnouncer periodically broadcasts a minimal RFC 6762 DNS-SD announcement
// for _shinpanda._tcp.local. and answers multicast PTR/SRV/TXT queries.
// Fails silently when venue Wi-Fi blocks multicast (manual IP+code always works).
type MDNSAnnouncer struct {
	svc    MDNSService
	conn   *net.UDPConn
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// StartMDNSAnnouncer starts broadcasting svc on 224.0.0.251:5353.
func StartMDNSAnnouncer(svc MDNSService) (*MDNSAnnouncer, error) {
	addr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, addr)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &MDNSAnnouncer{svc: svc, conn: conn, cancel: cancel}
	packet := buildMDNSResponse(svc)

	// Periodic announcement + listener for incoming PTR queries.
	a.wg.Add(2)
	go func() {
		defer a.wg.Done()
		sendConn, err := net.DialUDP("udp4", nil, addr)
		if err != nil {
			return
		}
		defer func() { _ = sendConn.Close() }()
		_, _ = sendConn.Write(packet)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				_, _ = sendConn.Write(packet)
			}
		}
	}()
	go func() {
		defer a.wg.Done()
		buf := make([]byte, 2048)
		for {
			_ = conn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			n, _, err := conn.ReadFromUDP(buf)
			if ctx.Err() != nil {
				return
			}
			if err != nil || n < 12 {
				continue
			}
			// If query (QR == 0) mentions _shinpanda, respond immediately.
			if buf[2]&0x80 == 0 && bytes.Contains(bytes.ToLower(buf[:n]), []byte("shinpanda")) {
				if sendConn, derr := net.DialUDP("udp4", nil, addr); derr == nil {
					_, _ = sendConn.Write(packet)
					_ = sendConn.Close()
				}
			}
		}
	}()
	return a, nil
}

// Close stops the mDNS announcer cleanly.
func (a *MDNSAnnouncer) Close() {
	if a == nil {
		return
	}
	a.cancel()
	_ = a.conn.Close()
	a.wg.Wait()
}

// DiscoverLANHubs sends an mDNS PTR query for _shinpanda._tcp.local. and collects
// responses for up to timeout. Returns nil without error if multicast is blocked.
func DiscoverLANHubs(ctx context.Context, timeout time.Duration) []MDNSService {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	maddr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return nil
	}
	conn, err := net.ListenMulticastUDP("udp4", nil, maddr)
	if err != nil {
		return nil
	}
	defer func() { _ = conn.Close() }()

	query := buildMDNSQuery(mdnsServiceType)
	if sendConn, derr := net.DialUDP("udp4", nil, maddr); derr == nil {
		_, _ = sendConn.Write(query)
		_ = sendConn.Close()
	}

	deadline := time.Now().Add(timeout)
	found := map[string]MDNSService{}
	buf := make([]byte, 4096)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			break
		}
		_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
		n, src, err := conn.ReadFromUDP(buf)
		if err != nil || n < 12 {
			continue
		}
		if buf[2]&0x80 == 0 {
			continue // ignore queries
		}
		if svc, ok := parseMDNSResponse(buf[:n], src); ok {
			key := fmt.Sprintf("%s@%s:%d", svc.TournamentID, svc.Host, svc.Port)
			found[key] = svc
		}
	}
	out := make([]MDNSService, 0, len(found))
	for _, svc := range found {
		out = append(out, svc)
	}
	return out
}

func encodeDNSName(name string) []byte {
	var buf bytes.Buffer
	for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
		if label == "" || len(label) > 63 {
			continue
		}
		buf.WriteByte(byte(len(label)))
		buf.WriteString(label)
	}
	buf.WriteByte(0)
	return buf.Bytes()
}

func buildMDNSQuery(service string) []byte {
	var buf bytes.Buffer
	// Header: ID=0, Flags=0 (query), QDCOUNT=1, AN=0, NS=0, AR=0
	buf.Write([]byte{0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 0})
	buf.Write(encodeDNSName(service))
	// QTYPE=PTR(12), QCLASS=IN(1)
	buf.Write([]byte{0, 12, 0, 1})
	return buf.Bytes()
}

func buildMDNSResponse(svc MDNSService) []byte {
	var txt bytes.Buffer
	writeTXT := func(kv string) {
		if len(kv) > 255 {
			kv = kv[:255]
		}
		txt.WriteByte(byte(len(kv)))
		txt.WriteString(kv)
	}
	writeTXT("v=2")
	writeTXT("id=" + string(svc.TournamentID))
	writeTXT("name=" + svc.TournamentName)
	writeTXT("port=" + strconv.Itoa(svc.Port))
	if svc.AuthorityRev != "" {
		writeTXT("rev=" + svc.AuthorityRev)
	}
	instanceName := string(svc.TournamentID) + "." + mdnsServiceType

	var buf bytes.Buffer
	// Header: ID=0, Flags=0x8400 (authoritative response), QD=0, AN=1 (TXT), NS=0, AR=0
	buf.Write([]byte{0, 0, 0x84, 0x00, 0, 0, 0, 1, 0, 0, 0, 0})
	buf.Write(encodeDNSName(instanceName))
	// TYPE=TXT(16), CLASS=IN(1), TTL=120
	buf.Write([]byte{0, 16, 0, 1, 0, 0, 0, 120})
	var rdlen [2]byte
	binary.BigEndian.PutUint16(rdlen[:], uint16(txt.Len()))
	buf.Write(rdlen[:])
	buf.Write(txt.Bytes())
	return buf.Bytes()
}

func parseMDNSResponse(pkt []byte, src *net.UDPAddr) (MDNSService, bool) {
	if len(pkt) < 12 || !bytes.Contains(bytes.ToLower(pkt), []byte("shinpanda")) {
		return MDNSService{}, false
	}
	anCount := int(binary.BigEndian.Uint16(pkt[6:8]))
	qdCount := int(binary.BigEndian.Uint16(pkt[4:6]))
	off := 12
	for range qdCount {
		next, ok := skipDNSName(pkt, off)
		if !ok || next+4 > len(pkt) {
			return MDNSService{}, false
		}
		off = next + 4
	}
	for range anCount {
		next, ok := skipDNSName(pkt, off)
		if !ok || next+10 > len(pkt) {
			return MDNSService{}, false
		}
		rrType := binary.BigEndian.Uint16(pkt[next : next+2])
		rdLen := int(binary.BigEndian.Uint16(pkt[next+8 : next+10]))
		rdataStart := next + 10
		if rdataStart+rdLen > len(pkt) {
			return MDNSService{}, false
		}
		if rrType == 16 { // TXT
			kv := map[string]string{}
			pos := rdataStart
			end := rdataStart + rdLen
			for pos < end {
				l := int(pkt[pos])
				pos++
				if pos+l > end {
					break
				}
				entry := string(pkt[pos : pos+l])
				pos += l
				if k, v, ok := strings.Cut(entry, "="); ok {
					kv[k] = v
				}
			}
			tid := core.EntityID(kv["id"])
			port, _ := strconv.Atoi(kv["port"])
			if tid.Valid() && port > 0 && src != nil {
				return MDNSService{
					TournamentID:   tid,
					TournamentName: kv["name"],
					Host:           src.IP.String(),
					Port:           port,
					AuthorityRev:   kv["rev"],
				}, true
			}
		}
		off = rdataStart + rdLen
	}
	return MDNSService{}, false
}

func skipDNSName(pkt []byte, off int) (int, bool) {
	for off < len(pkt) {
		l := int(pkt[off])
		if l == 0 {
			return off + 1, true
		}
		if l&0xC0 == 0xC0 {
			if off+2 > len(pkt) {
				return 0, false
			}
			return off + 2, true
		}
		off += 1 + l
	}
	return 0, false
}
