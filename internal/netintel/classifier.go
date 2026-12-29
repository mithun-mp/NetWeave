package netintel

import (
	"strings"

	"netweave.local/netweave/internal/domain"
)

// Observation is the consumer-owned, OS-neutral interface observation consumed by internal/netintel.
// Composition roots adapt platform.InterfaceObservation into this type so internal/netintel never
// imports internal/platform (preserving DEPENDENCY_ARCHITECTURE.md).
type Observation struct {
	Platform           string
	IfIndex            uint32
	IPv4IfIndex        uint32
	IPv6IfIndex        uint32
	LUID               *uint64
	AdapterGUID        string
	InterfaceGUID      string
	NetworkGUID        string
	Name               string
	FriendlyName       string
	Description        string
	NativeType         uint32
	TunnelType         uint32
	AdminState         domain.OperState
	OperState          domain.OperState
	Carrier            *bool
	RawMTU             uint32
	EffectiveMTU       *uint32
	TxLinkSpeedBps     *uint64
	RxLinkSpeedBps     *uint64
	HasGateway         *bool
	DNSServerCount     int
	Addresses          []AddressInfo
	MAC                *string
	PermanentMAC       *string
	BusHint            string
	LinkKind           string
	Driver             string
	HasWireless        bool
	HardwareFlag       *bool
	FilterFlag         *bool
	ConnectorPresent   *bool
	PhysicalMediumType *uint32
	Uncertain          bool
	Notes              []string
}

// AddressInfo captures minimal address metadata needed for capability evaluation.
type AddressInfo struct {
	IP        string
	Family    domain.AddressFamily
	PrefixLen int
	Scope     string
}

// Category is the deterministic hardware/transport classification category.
type Category string

const (
	CategoryWiFi               Category = "physical-wifi"
	CategoryEthernet           Category = "physical-ethernet"
	CategoryUSBAdapter         Category = "usb-adapter"
	CategoryUSBTetherCandidate Category = "usb-tether-candidate"
	CategoryCellular           Category = "cellular"
	CategoryBluetooth          Category = "bluetooth"
	CategoryLoopback           Category = "loopback"
	CategoryVirtual            Category = "virtual"
	CategoryVPNTunnel          Category = "vpn-tunnel"
	CategoryUnknown            Category = "unknown"
)

// DeviceNature separates physical NICs from logical/virtual interfaces.
type DeviceNature string

const (
	NaturePhysical DeviceNature = "physical"
	NatureLogical  DeviceNature = "logical"
	NatureUnknown  DeviceNature = "unknown"
)

// BusType represents the host connection bus when known.
type BusType string

const (
	BusPCI       BusType = "pci"
	BusUSB       BusType = "usb"
	BusBluetooth BusType = "bluetooth"
	BusVirtual   BusType = "virtual"
	BusUnknown   BusType = "unknown"
)

// TetheringEvidence communicates strength of smartphone tethering indicators.
type TetheringEvidence string

const (
	TetherNone   TetheringEvidence = "none"
	TetherWeak   TetheringEvidence = "weak"
	TetherStrong TetheringEvidence = "strong"
)

// ClassConfidence communicates evidence certainty without fabricated probabilities.
type ClassConfidence string

const (
	ConfidenceReliable    ClassConfidence = "reliable"
	ConfidenceProbable    ClassConfidence = "probable"
	ConfidenceUnknown     ClassConfidence = "unknown"
	ConfidenceConflicting ClassConfidence = "conflicting"
)

// ClassificationResult is an explainable, immutable result produced by Classify.
type ClassificationResult struct {
	Category   Category          `json:"category"`
	Nature     DeviceNature      `json:"nature"`
	Bus        BusType           `json:"bus"`
	Tethering  TetheringEvidence `json:"tethering"`
	Confidence ClassConfidence   `json:"confidence"`
	Uncertain  bool              `json:"uncertain"`
	Reasons    []string          `json:"reasons"`
}

// Clone returns a deep copy of ClassificationResult.
func (c ClassificationResult) Clone() ClassificationResult {
	cp := c
	if c.Reasons != nil {
		cp.Reasons = make([]string, len(c.Reasons))
		copy(cp.Reasons, c.Reasons)
	}
	return cp
}

// Windows IANA IfType & NDIS PhysicalMediumType constants (documented in win32 ipifcons.h / ntddndis.h).
const (
	winIfTypeEthernetCSMACD   uint32 = 6
	winIfTypeSoftwareLoopback uint32 = 24
	winIfTypeIEEE80211        uint32 = 71
	winIfTypeTunnel           uint32 = 131
	winIfTypeWWANPP           uint32 = 243
	winIfTypeWWANPP2          uint32 = 244

	ndisMediumWirelessWan uint32 = 8
	ndisMediumBluetooth   uint32 = 10
	ndisMedium802_3       uint32 = 14

	linuxARPHrdEther    uint32 = 1
	linuxARPHrdLoopback uint32 = 772
	linuxARPHrdIEEE802  uint32 = 801
	linuxARPHrdRadiotap uint32 = 803
)

// Classify deterministically classifies an interface observation using structured native
// evidence first and names/descriptions strictly as supporting hints.
func Classify(obs Observation) ClassificationResult {
	res := ClassificationResult{
		Category:   CategoryUnknown,
		Nature:     NatureUnknown,
		Bus:        BusUnknown,
		Tethering:  TetherNone,
		Confidence: ConfidenceUnknown,
		Uncertain:  obs.Uncertain,
	}
	if obs.Uncertain {
		res.Reasons = append(res.Reasons, "discovery_marked_uncertain")
	}
	if obs.Platform == "linux" {
		classifyLinux(obs, &res)
	} else {
		classifyWindowsOrGeneric(obs, &res)
	}
	if res.Uncertain && res.Confidence == ConfidenceReliable {
		res.Confidence = ConfidenceConflicting
	}
	if len(res.Reasons) == 0 {
		res.Reasons = []string{"insufficient_native_evidence"}
	}
	return res
}

func classifyWindowsOrGeneric(obs Observation, res *ClassificationResult) {
	desc := strings.ToLower(obs.Description)
	friendly := strings.ToLower(obs.FriendlyName)
	combined := desc + " " + friendly

	// 1. Strong loopback evidence (never overridden by HardwareFlag=true, e.g. Npcap loopback).
	if obs.NativeType == winIfTypeSoftwareLoopback {
		res.Category = CategoryLoopback
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "win_if_type_software_loopback_24")
		return
	}
	if strings.Contains(desc, "loopback") {
		res.Category = CategoryLoopback
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Reasons = append(res.Reasons, "loopback_description_hint")
		if obs.HardwareFlag != nil && *obs.HardwareFlag {
			res.Uncertain = true
			res.Confidence = ConfidenceConflicting
			res.Reasons = append(res.Reasons, "conflict_hardware_flag_true_on_loopback")
		} else {
			res.Confidence = ConfidenceProbable
		}
		return
	}

	// 2. Tunnel / VPN interfaces.
	if obs.NativeType == winIfTypeTunnel || obs.TunnelType != 0 ||
		strings.Contains(combined, "wireguard") || strings.Contains(combined, "openvpn") || strings.Contains(combined, "wintun") || strings.Contains(combined, "tap-windows") {
		res.Category = CategoryVPNTunnel
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		if obs.NativeType == winIfTypeTunnel || obs.TunnelType != 0 {
			res.Confidence = ConfidenceReliable
			res.Reasons = append(res.Reasons, "win_tunnel_type")
		} else {
			res.Confidence = ConfidenceProbable
			res.Reasons = append(res.Reasons, "vpn_description_hint")
		}
		return
	}

	// 3. Cellular / Mobile Broadband.
	if obs.NativeType == winIfTypeWWANPP || obs.NativeType == winIfTypeWWANPP2 ||
		(obs.PhysicalMediumType != nil && *obs.PhysicalMediumType == ndisMediumWirelessWan) {
		res.Category = CategoryCellular
		res.Nature = NaturePhysical
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "win_wwan_medium_or_type")
		return
	}

	// 4. Bluetooth PAN / network connection.
	if (obs.PhysicalMediumType != nil && *obs.PhysicalMediumType == ndisMediumBluetooth) ||
		strings.Contains(combined, "bluetooth") {
		res.Category = CategoryBluetooth
		res.Nature = NatureLogical
		res.Bus = BusBluetooth
		if obs.PhysicalMediumType != nil && *obs.PhysicalMediumType == ndisMediumBluetooth {
			res.Confidence = ConfidenceReliable
			res.Reasons = append(res.Reasons, "win_ndis_bluetooth_medium")
		} else {
			res.Confidence = ConfidenceProbable
			res.Reasons = append(res.Reasons, "bluetooth_description_hint")
		}
		return
	}

	// 5. Explicit filter / non-hardware virtual interfaces.
	if obs.FilterFlag != nil && *obs.FilterFlag {
		res.Category = CategoryVirtual
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "win_filter_interface_flag")
		return
	}

	// 6. Wi-Fi & Wi-Fi Direct virtual adapters (IF_TYPE_71).
	if obs.NativeType == winIfTypeIEEE80211 {
		if strings.Contains(desc, "wi-fi direct") || strings.Contains(desc, "virtual adapter") ||
			strings.HasPrefix(friendly, "local area connection*") {
			res.Category = CategoryVirtual
			res.Nature = NatureLogical
			res.Bus = BusVirtual
			res.Confidence = ConfidenceProbable
			res.Reasons = append(res.Reasons, "win_if_type_71_wifi_direct_virtual")
			return
		}
		if obs.HardwareFlag != nil && !*obs.HardwareFlag {
			res.Category = CategoryVirtual
			res.Nature = NatureLogical
			res.Bus = BusVirtual
			res.Confidence = ConfidenceReliable
			res.Reasons = append(res.Reasons, "win_if_type_71_hardware_flag_false")
			return
		}
		if obs.HardwareFlag != nil && *obs.HardwareFlag {
			res.Category = CategoryWiFi
			res.Nature = NaturePhysical
			res.Confidence = ConfidenceReliable
			res.Reasons = append(res.Reasons, "win_if_type_71_hardware_flag_true")
			if strings.Contains(desc, "usb") {
				res.Bus = BusUSB
				res.Reasons = append(res.Reasons, "usb_description_hint")
			}
			return
		}
		res.Category = CategoryWiFi
		res.Nature = NatureUnknown
		res.Confidence = ConfidenceProbable
		res.Reasons = append(res.Reasons, "win_if_type_71_missing_hw_flag")
		return
	}

	// 7. IF_TYPE_6: NEVER blindly assume physical Ethernet! Check hardware/tethering/virtual flags.
	if obs.NativeType == winIfTypeEthernetCSMACD {
		if obs.HardwareFlag != nil && !*obs.HardwareFlag {
			res.Category = CategoryVirtual
			res.Nature = NatureLogical
			res.Bus = BusVirtual
			res.Confidence = ConfidenceReliable
			res.Reasons = append(res.Reasons, "win_if_type_6_hardware_flag_false")
			return
		}
		if isTetherHint(combined) {
			res.Category = CategoryUSBTetherCandidate
			res.Nature = NaturePhysical
			res.Bus = BusUSB
			res.Tethering = TetherWeak
			res.Confidence = ConfidenceProbable
			res.Reasons = append(res.Reasons, "usb_tether_keyword_hint_unverified")
			return
		}
		if obs.HardwareFlag != nil && *obs.HardwareFlag {
			if strings.Contains(desc, "usb") {
				res.Category = CategoryUSBAdapter
				res.Nature = NaturePhysical
				res.Bus = BusUSB
				res.Confidence = ConfidenceProbable
				res.Reasons = append(res.Reasons, "win_if_type_6_hw_true_usb_hint")
				return
			}
			if obs.PhysicalMediumType != nil && *obs.PhysicalMediumType == ndisMedium802_3 {
				res.Category = CategoryEthernet
				res.Nature = NaturePhysical
				res.Confidence = ConfidenceReliable
				res.Reasons = append(res.Reasons, "win_if_type_6_hw_true_ndis_802_3")
				return
			}
			if obs.ConnectorPresent != nil && *obs.ConnectorPresent {
				res.Category = CategoryEthernet
				res.Nature = NaturePhysical
				res.Confidence = ConfidenceProbable
				res.Reasons = append(res.Reasons, "win_if_type_6_hw_true_connector_present")
				return
			}
		}
		res.Reasons = append(res.Reasons, "win_if_type_6_insufficient_evidence")
	}
}

func classifyLinux(obs Observation, res *ClassificationResult) {
	kind := strings.ToLower(obs.LinkKind)
	drv := strings.ToLower(obs.Driver)
	bus := strings.ToLower(obs.BusHint)

	// 1. Loopback.
	if obs.NativeType == linuxARPHrdLoopback {
		res.Category = CategoryLoopback
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "linux_arphrd_loopback")
		return
	}

	// 2. Tunnel / VPN link kinds.
	switch kind {
	case "tun", "tap", "wireguard", "ipip", "gre", "sit", "vti":
		res.Category = CategoryVPNTunnel
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "linux_link_kind_"+kind)
		return
	case "veth", "bridge", "vlan", "dummy", "bond", "macvlan", "ipvlan":
		res.Category = CategoryVirtual
		res.Nature = NatureLogical
		res.Bus = BusVirtual
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "linux_link_kind_"+kind)
		return
	}

	// 3. Bus hint.
	switch bus {
	case "usb":
		res.Bus = BusUSB
	case "pci":
		res.Bus = BusPCI
	}

	// 4. Wireless (phy/sysfs wireless or ARPHRD_IEEE80211).
	if obs.HasWireless || obs.NativeType == linuxARPHrdIEEE802 || obs.NativeType == linuxARPHrdRadiotap {
		res.Category = CategoryWiFi
		res.Nature = NaturePhysical
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "linux_wireless_metadata")
		return
	}

	// 5. USB tethering candidates vs plain USB Ethernet (USB alone does NOT prove tethering!).
	if bus == "usb" {
		if drv == "rndis_host" || drv == "cdc_ncm" || drv == "ipheth" {
			res.Category = CategoryUSBTetherCandidate
			res.Nature = NaturePhysical
			res.Tethering = TetherWeak
			res.Confidence = ConfidenceProbable
			res.Reasons = append(res.Reasons, "linux_usb_tether_driver_"+drv)
			return
		}
		res.Category = CategoryUSBAdapter
		res.Nature = NaturePhysical
		res.Confidence = ConfidenceProbable
		res.Reasons = append(res.Reasons, "linux_usb_bus_without_tether_driver")
		return
	}

	// 6. Cellular drivers.
	if drv == "qmi_wwan" || drv == "cdc_mbim" {
		res.Category = CategoryCellular
		res.Nature = NaturePhysical
		res.Confidence = ConfidenceProbable
		res.Reasons = append(res.Reasons, "linux_wwan_driver_"+drv)
		return
	}

	// 7. Physical Ethernet (PCI bus + ARPHRD_ETHER + no virtual link_kind).
	if obs.NativeType == linuxARPHrdEther && bus == "pci" && kind == "" {
		res.Category = CategoryEthernet
		res.Nature = NaturePhysical
		res.Confidence = ConfidenceReliable
		res.Reasons = append(res.Reasons, "linux_pci_arphrd_ether")
		return
	}

	res.Reasons = append(res.Reasons, "linux_insufficient_metadata")
}

func isTetherHint(combined string) bool {
	for _, kw := range []string{"rndis", "remote ndis", "android", "iphone", "tether", "mobile hotspot"} {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}
