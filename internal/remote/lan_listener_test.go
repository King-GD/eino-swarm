package remote

import (
	"net"
	"net/netip"
	"strconv"
	"testing"
)

func TestLANCandidateAdmitsPeerFromAnyAdvertisedSubnet(t *testing.T) {
	primary := netip.MustParsePrefix("192.168.10.5/24")
	secondary := netip.MustParsePrefix("10.8.0.2/24")
	candidate := &lanCandidate{
		listeners: []lanListener{
			{subnet: primary},
			{subnet: secondary},
		},
	}
	// Same-host hairpin may present the secondary interface as the TCP peer
	// even when the phone dialed the primary advertised endpoint.
	if !candidate.admitsPeer(netip.MustParseAddr("10.8.0.2")) {
		t.Fatal("peer on another advertised local subnet was refused")
	}
	if !candidate.admitsPeer(netip.MustParseAddr("192.168.10.40")) {
		t.Fatal("on-link peer of the dialed subnet was refused")
	}
	if candidate.admitsPeer(netip.MustParseAddr("203.0.113.9")) {
		t.Fatal("public peer was admitted")
	}
	if candidate.admitsPeer(netip.MustParseAddr("127.0.0.1")) {
		t.Fatal("loopback peer admitted without hermetic override")
	}
}

func TestHermeticLANOfferListensOnLoopback(t *testing.T) {
	useHermeticLAN(t)
	candidate, err := openLANCandidate(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(candidate.close)
	if len(candidate.offer.Endpoints) != 1 || candidate.offer.Endpoints[0].Host != "127.0.0.1" {
		t.Fatalf("hermetic offer endpoints=%+v", candidate.offer.Endpoints)
	}
	raw, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(candidate.offer.Endpoints[0].Port)))
	if err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
}
