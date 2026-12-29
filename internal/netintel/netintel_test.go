package netintel

import (
	"slices"
	"testing"

	"netweave.local/netweave/internal/domain"
)

func boolPtr(b bool) *bool    { return &b }
func u32Ptr(v uint32) *uint32 { return &v }
func u64Ptr(v uint64) *uint64 { return &v }
func strPtr(s string) *string { return &s }

func TestClassifyWindowsAndGeneric(t *testing.T) {
	tests := []struct {
		name     string
		obs      Observation
		wantCat  Category
		wantNat  DeviceNature
		wantBus  BusType
		wantTeth TetheringEvidence
		wantConf ClassConfidence
		wantUnc  bool
		wantReas string
	}{
		{
			name: "windows software loopback 24",
			obs: Observation{
				Platform:   "windows",
				NativeType: winIfTypeSoftwareLoopback,
			},
			wantCat:  CategoryLoopback,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_if_type_software_loopback_24",
		},
		{
			name: "npcap loopback conflict hardware flag true",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				Description:  "Npcap Loopback Adapter",
				HardwareFlag: boolPtr(true),
			},
			wantCat:  CategoryLoopback,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceConflicting,
			wantUnc:  true,
			wantReas: "conflict_hardware_flag_true_on_loopback",
		},
		{
			name: "loopback description without hardware flag",
			obs: Observation{
				Platform:    "windows",
				NativeType:  winIfTypeEthernetCSMACD,
				Description: "Software Loopback Mock",
			},
			wantCat:  CategoryLoopback,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "loopback_description_hint",
		},
		{
			name: "windows tunnel by native type",
			obs: Observation{
				Platform:   "windows",
				NativeType: winIfTypeTunnel,
			},
			wantCat:  CategoryVPNTunnel,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_tunnel_type",
		},
		{
			name: "windows wireguard hint",
			obs: Observation{
				Platform:    "windows",
				NativeType:  winIfTypeEthernetCSMACD,
				Description: "WireGuard Tunnel",
			},
			wantCat:  CategoryVPNTunnel,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "vpn_description_hint",
		},
		{
			name: "windows cellular wwan",
			obs: Observation{
				Platform:   "windows",
				NativeType: winIfTypeWWANPP2,
			},
			wantCat:  CategoryCellular,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_wwan_medium_or_type",
		},
		{
			name: "windows bluetooth ndis medium",
			obs: Observation{
				Platform:           "windows",
				NativeType:         winIfTypeEthernetCSMACD,
				PhysicalMediumType: u32Ptr(ndisMediumBluetooth),
			},
			wantCat:  CategoryBluetooth,
			wantNat:  NatureLogical,
			wantBus:  BusBluetooth,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_ndis_bluetooth_medium",
		},
		{
			name: "windows bluetooth description hint",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				FriendlyName: "Bluetooth Network Connection",
			},
			wantCat:  CategoryBluetooth,
			wantNat:  NatureLogical,
			wantBus:  BusBluetooth,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "bluetooth_description_hint",
		},
		{
			name: "windows filter flag virtual",
			obs: Observation{
				Platform:   "windows",
				NativeType: winIfTypeEthernetCSMACD,
				FilterFlag: boolPtr(true),
			},
			wantCat:  CategoryVirtual,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_filter_interface_flag",
		},
		{
			name: "windows wifi direct virtual adapter",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				FriendlyName: "Local Area Connection* 1",
				Description:  "Microsoft Wi-Fi Direct Virtual Adapter",
				HardwareFlag: boolPtr(false),
			},
			wantCat:  CategoryVirtual,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "win_if_type_71_wifi_direct_virtual",
		},
		{
			name: "windows wifi hardware flag false",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				Description:  "Simulated Wireless",
				HardwareFlag: boolPtr(false),
			},
			wantCat:  CategoryVirtual,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_if_type_71_hardware_flag_false",
		},
		{
			name: "windows physical wifi",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				Description:  "Generic 802.11 Wireless Adapter",
				HardwareFlag: boolPtr(true),
			},
			wantCat:  CategoryWiFi,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_if_type_71_hardware_flag_true",
		},
		{
			name: "windows usb wifi",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				Description:  "Generic USB 802.11 Adapter",
				HardwareFlag: boolPtr(true),
			},
			wantCat:  CategoryWiFi,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "usb_description_hint",
		},
		{
			name: "windows wifi missing hardware flag",
			obs: Observation{
				Platform:    "windows",
				NativeType:  winIfTypeIEEE80211,
				Description: "Generic Wireless",
			},
			wantCat:  CategoryWiFi,
			wantNat:  NatureUnknown,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "win_if_type_71_missing_hw_flag",
		},
		{
			name: "windows if_type_6 hardware false overrides tether hint",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				Description:  "Virtual Tether Test Adapter",
				HardwareFlag: boolPtr(false),
			},
			wantCat:  CategoryVirtual,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_if_type_6_hardware_flag_false",
		},
		{
			name: "windows usb tether candidate",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				Description:  "Remote NDIS Compatible Device",
				HardwareFlag: boolPtr(true),
			},
			wantCat:  CategoryUSBTetherCandidate,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherWeak,
			wantConf: ConfidenceProbable,
			wantReas: "usb_tether_keyword_hint_unverified",
		},
		{
			name: "windows usb ethernet adapter",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				Description:  "USB Gigabit Ethernet Adapter",
				HardwareFlag: boolPtr(true),
			},
			wantCat:  CategoryUSBAdapter,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "win_if_type_6_hw_true_usb_hint",
		},
		{
			name: "windows physical ethernet ndis 802.3",
			obs: Observation{
				Platform:           "windows",
				NativeType:         winIfTypeEthernetCSMACD,
				Description:        "Generic PCIe Controller",
				HardwareFlag:       boolPtr(true),
				PhysicalMediumType: u32Ptr(ndisMedium802_3),
			},
			wantCat:  CategoryEthernet,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "win_if_type_6_hw_true_ndis_802_3",
		},
		{
			name: "windows physical ethernet connector present",
			obs: Observation{
				Platform:         "windows",
				NativeType:       winIfTypeEthernetCSMACD,
				Description:      "Generic Controller",
				HardwareFlag:     boolPtr(true),
				ConnectorPresent: boolPtr(true),
			},
			wantCat:  CategoryEthernet,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "win_if_type_6_hw_true_connector_present",
		},
		{
			name: "windows if_type_6 insufficient evidence stays unknown",
			obs: Observation{
				Platform:   "windows",
				NativeType: winIfTypeEthernetCSMACD,
			},
			wantCat:  CategoryUnknown,
			wantNat:  NatureUnknown,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceUnknown,
			wantReas: "win_if_type_6_insufficient_evidence",
		},
		{
			name: "discovery uncertain downgrades reliable to conflicting",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				HardwareFlag: boolPtr(true),
				Uncertain:    true,
			},
			wantCat:  CategoryWiFi,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceConflicting,
			wantUnc:  true,
			wantReas: "discovery_marked_uncertain",
		},
		{
			name: "generic unknown type",
			obs: Observation{
				Platform:   "darwin",
				NativeType: 999,
			},
			wantCat:  CategoryUnknown,
			wantNat:  NatureUnknown,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceUnknown,
			wantReas: "insufficient_native_evidence",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.obs)
			if got.Category != tc.wantCat || got.Nature != tc.wantNat || got.Bus != tc.wantBus ||
				got.Tethering != tc.wantTeth || got.Confidence != tc.wantConf || got.Uncertain != tc.wantUnc {
				t.Fatalf("Classify() = %+v, want cat=%s nat=%s bus=%s teth=%s conf=%s unc=%v",
					got, tc.wantCat, tc.wantNat, tc.wantBus, tc.wantTeth, tc.wantConf, tc.wantUnc)
			}
			if !slices.Contains(got.Reasons, tc.wantReas) {
				t.Errorf("Reasons %v missing %q", got.Reasons, tc.wantReas)
			}
			// Verify Clone deep copy.
			cp := got.Clone()
			if len(cp.Reasons) > 0 {
				cp.Reasons[0] = "mutated"
				if got.Reasons[0] == "mutated" {
					t.Fatalf("Clone did not deep copy Reasons")
				}
			}
		})
	}
}

func TestClassifyLinux(t *testing.T) {
	tests := []struct {
		name     string
		obs      Observation
		wantCat  Category
		wantNat  DeviceNature
		wantBus  BusType
		wantTeth TetheringEvidence
		wantConf ClassConfidence
		wantReas string
	}{
		{
			name:     "linux loopback",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdLoopback},
			wantCat:  CategoryLoopback,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_arphrd_loopback",
		},
		{
			name:     "linux wireguard tunnel",
			obs:      Observation{Platform: "linux", LinkKind: "wireguard"},
			wantCat:  CategoryVPNTunnel,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_link_kind_wireguard",
		},
		{
			name:     "linux veth virtual",
			obs:      Observation{Platform: "linux", LinkKind: "veth"},
			wantCat:  CategoryVirtual,
			wantNat:  NatureLogical,
			wantBus:  BusVirtual,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_link_kind_veth",
		},
		{
			name:     "linux wireless sysfs",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther, BusHint: "pci", HasWireless: true},
			wantCat:  CategoryWiFi,
			wantNat:  NaturePhysical,
			wantBus:  BusPCI,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_wireless_metadata",
		},
		{
			name:     "linux usb wifi",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdIEEE802, BusHint: "usb"},
			wantCat:  CategoryWiFi,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_wireless_metadata",
		},
		{
			name:     "linux usb tether driver rndis_host",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther, BusHint: "usb", Driver: "rndis_host"},
			wantCat:  CategoryUSBTetherCandidate,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherWeak,
			wantConf: ConfidenceProbable,
			wantReas: "linux_usb_tether_driver_rndis_host",
		},
		{
			name:     "linux usb ethernet without tether driver",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther, BusHint: "usb", Driver: "r8152"},
			wantCat:  CategoryUSBAdapter,
			wantNat:  NaturePhysical,
			wantBus:  BusUSB,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "linux_usb_bus_without_tether_driver",
		},
		{
			name:     "linux cellular qmi_wwan",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther, Driver: "qmi_wwan"},
			wantCat:  CategoryCellular,
			wantNat:  NaturePhysical,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceProbable,
			wantReas: "linux_wwan_driver_qmi_wwan",
		},
		{
			name:     "linux pci ethernet",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther, BusHint: "pci"},
			wantCat:  CategoryEthernet,
			wantNat:  NaturePhysical,
			wantBus:  BusPCI,
			wantTeth: TetherNone,
			wantConf: ConfidenceReliable,
			wantReas: "linux_pci_arphrd_ether",
		},
		{
			name:     "linux insufficient metadata",
			obs:      Observation{Platform: "linux", NativeType: linuxARPHrdEther},
			wantCat:  CategoryUnknown,
			wantNat:  NatureUnknown,
			wantBus:  BusUnknown,
			wantTeth: TetherNone,
			wantConf: ConfidenceUnknown,
			wantReas: "linux_insufficient_metadata",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.obs)
			if got.Category != tc.wantCat || got.Nature != tc.wantNat || got.Bus != tc.wantBus ||
				got.Tethering != tc.wantTeth || got.Confidence != tc.wantConf {
				t.Fatalf("Classify() = %+v, want cat=%s nat=%s bus=%s teth=%s conf=%s",
					got, tc.wantCat, tc.wantNat, tc.wantBus, tc.wantTeth, tc.wantConf)
			}
			if !slices.Contains(got.Reasons, tc.wantReas) {
				t.Errorf("Reasons %v missing %q", got.Reasons, tc.wantReas)
			}
		})
	}
}

func TestEvaluateCapabilities(t *testing.T) {
	tests := []struct {
		name      string
		obs       Observation
		wantV4    bool
		wantV6    bool
		wantUV4   bool
		wantUV6   bool
		wantLL    bool
		wantBind  bool
		wantReady bool
		wantMTU4  bool
		wantMTU6  bool
	}{
		{
			name: "windows dual stack physical ethernet up with gateway",
			obs: Observation{
				Platform:           "windows",
				NativeType:         winIfTypeEthernetCSMACD,
				HardwareFlag:       boolPtr(true),
				PhysicalMediumType: u32Ptr(ndisMedium802_3),
				AdminState:         domain.OperStateUp,
				OperState:          domain.OperStateUp,
				Carrier:            boolPtr(true),
				EffectiveMTU:       u32Ptr(1500),
				TxLinkSpeedBps:     u64Ptr(1_000_000_000),
				RxLinkSpeedBps:     u64Ptr(1_000_000_000),
				HasGateway:         boolPtr(true),
				DNSServerCount:     2,
				Addresses: []AddressInfo{
					{IP: "192.0.2.10", Family: domain.AddressFamilyIPv4, PrefixLen: 24},
					{IP: "2001:db8::10", Family: domain.AddressFamilyIPv6, PrefixLen: 64},
				},
			},
			wantV4: true, wantV6: true, wantUV4: true, wantUV6: true,
			wantBind: true, wantReady: true, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "ipv4 link local only not ready",
			obs: Observation{
				Platform:           "windows",
				NativeType:         winIfTypeEthernetCSMACD,
				HardwareFlag:       boolPtr(true),
				PhysicalMediumType: u32Ptr(ndisMedium802_3),
				AdminState:         domain.OperStateUp,
				OperState:          domain.OperStateUp,
				HasGateway:         boolPtr(true),
				Addresses: []AddressInfo{
					{IP: "169.254.1.2", Family: domain.AddressFamilyIPv4, PrefixLen: 16},
					{IP: "fe80::1", Family: domain.AddressFamilyIPv6, PrefixLen: 64},
					{IP: "0.0.0.0", Family: domain.AddressFamilyIPv4, PrefixLen: 0},
					{IP: "not-an-ip", Family: domain.AddressFamilyIPv4, PrefixLen: 24},
				},
			},
			wantV4: true, wantV6: true, wantLL: true,
			wantBind: true, wantReady: false, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "down wifi with gateway is not ready",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeIEEE80211,
				HardwareFlag: boolPtr(true),
				AdminState:   domain.OperStateUp,
				OperState:    domain.OperStateDown,
				HasGateway:   boolPtr(true),
				Addresses:    []AddressInfo{{IP: "198.51.100.5", Family: domain.AddressFamilyIPv4, PrefixLen: 24}},
			},
			wantV4: true, wantUV4: true, wantBind: true, wantReady: false, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "linux ethernet unknown gateway and unknown mtu",
			obs: Observation{
				Platform:   "linux",
				NativeType: linuxARPHrdEther,
				BusHint:    "pci",
				AdminState: domain.OperStateUp,
				OperState:  domain.OperStateUp,
				HasGateway: nil,
				Addresses:  []AddressInfo{{IP: "203.0.113.7", Family: domain.AddressFamilyIPv4, PrefixLen: 24}},
			},
			wantV4: true, wantUV4: true, wantBind: true, wantReady: true, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "linux loopback mtu 65536 excluded from binding and ready",
			obs: Observation{
				Platform:     "linux",
				NativeType:   linuxARPHrdLoopback,
				AdminState:   domain.OperStateUp,
				OperState:    domain.OperStateUp,
				EffectiveMTU: u32Ptr(65536),
				Addresses:    []AddressInfo{{IP: "127.0.0.1", Family: domain.AddressFamilyIPv4, PrefixLen: 8}},
			},
			wantV4: true, wantBind: false, wantReady: false, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "npcap loopback uncertain excluded",
			obs: Observation{
				Platform:     "windows",
				NativeType:   winIfTypeEthernetCSMACD,
				Description:  "Npcap Loopback Adapter",
				HardwareFlag: boolPtr(true),
				AdminState:   domain.OperStateUp,
				OperState:    domain.OperStateUp,
				Addresses:    []AddressInfo{{IP: "169.254.99.9", Family: domain.AddressFamilyIPv4, PrefixLen: 16}},
			},
			wantV4: true, wantLL: true, wantBind: false, wantReady: false, wantMTU4: true, wantMTU6: true,
		},
		{
			name: "absent gateway blocks preliminary operational",
			obs: Observation{
				Platform:           "windows",
				NativeType:         winIfTypeEthernetCSMACD,
				HardwareFlag:       boolPtr(true),
				PhysicalMediumType: u32Ptr(ndisMedium802_3),
				AdminState:         domain.OperStateUp,
				OperState:          domain.OperStateUp,
				HasGateway:         boolPtr(false),
				EffectiveMTU:       u32Ptr(900),
				Addresses:          []AddressInfo{{IP: "192.0.2.99", Family: domain.AddressFamilyIPv4, PrefixLen: 24}},
			},
			wantV4: true, wantUV4: true, wantBind: true, wantReady: false, wantMTU4: true, wantMTU6: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cls := Classify(tc.obs)
			capSum := EvaluateCapabilities(tc.obs, cls)
			if capSum.BindingVerified {
				t.Fatalf("BindingVerified must always be false in Phase 03.2")
			}
			if capSum.HasIPv4 != tc.wantV4 || capSum.HasIPv6 != tc.wantV6 ||
				capSum.HasUsableIPv4 != tc.wantUV4 || capSum.HasUsableIPv6 != tc.wantUV6 ||
				capSum.HasLinkLocalOnly != tc.wantLL || capSum.BindingPotential != tc.wantBind ||
				capSum.PreliminaryOperational != tc.wantReady ||
				capSum.SupportsIPv4MTU != tc.wantMTU4 || capSum.SupportsIPv6MTU != tc.wantMTU6 {
				t.Fatalf("EvaluateCapabilities() = %+v", capSum)
			}
		})
	}
}

func TestIdentityAndAdapterReplacementScenarios(t *testing.T) {
	// RFC 7042 documentation unicast MACs (globally unique bit pattern).
	const (
		mac1 = "00:00:5e:00:53:01"
		mac2 = "00:00:5e:00:53:02"
		mac7 = "00:00:5e:00:53:07"
		mac9 = "00:00:5e:00:53:09"
	)
	known := []KnownHardwareRecord{
		{
			HWID:          "hw-1",
			HostScope:     "host-a",
			InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
			AdapterGUID:   "{AAAAAAAA-AAAA-AAAA-AAAA-AAAAAAAAAAAA}",
			PermanentMAC:  mac1,
			BusHint:       "usb",
		},
		{
			HWID:          "hw-2",
			HostScope:     "host-a",
			InterfaceGUID: "{22222222-2222-2222-2222-222222222222}",
			PermanentMAC:  mac2,
			BusHint:       "pci",
		},
		{
			HWID:          "hw-other-host",
			HostScope:     "host-b",
			InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
			PermanentMAC:  mac1,
			BusHint:       "usb",
		},
	}

	// 1. Same hardware renamed -> matches by native GUID hint (NOT auto-inheriting HW policy alone).
	r := MatchHardware("host-a", Observation{
		FriendlyName:  "Renamed Wi-Fi 2",
		InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
	}, known)
	if r.Status != MatchMatched || r.MatchedHWID != "hw-1" || r.Confidence != IdentityGUIDHint || r.AllowHWPolicyInherit {
		t.Fatalf("renamed HW GUID-only match = %+v", r)
	}

	// 1b. GUID corroborated by globally-unique PermanentMAC+Bus -> allows HW policy inherit.
	r = MatchHardware("host-a", Observation{
		InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
		PermanentMAC:  strPtr(mac1),
		BusHint:       "usb",
	}, known)
	if r.Status != MatchMatched || r.Confidence != IdentityPermMACBus || !r.AllowHWPolicyInherit {
		t.Fatalf("corroborated match = %+v", r)
	}

	// 2. Randomized current MAC (different from permanent MAC) -> still matches via permanent MAC + bus.
	r = MatchHardware("host-a", Observation{
		MAC:          strPtr("06:aa:bb:cc:dd:ee"),
		PermanentMAC: strPtr(mac1),
		BusHint:      "usb",
	}, known)
	if r.Status != MatchMatched || r.MatchedHWID != "hw-1" || r.Confidence != IdentityPermMACBus {
		t.Fatalf("randomized MAC match = %+v", r)
	}

	// 2b. Locally administered, multicast, broadcast, all-zero, and malformed permanent MACs are rejected.
	for _, badMAC := range []string{"02:00:00:00:00:01", "01:00:5e:00:00:01", "ff:ff:ff:ff:ff:ff", "00:00:00:00:00:00", "not-a-mac"} {
		badKnown := []KnownHardwareRecord{{HWID: "hw-bad", HostScope: "host-a", PermanentMAC: badMAC, BusHint: "usb"}}
		if res := MatchHardware("host-a", Observation{PermanentMAC: strPtr(badMAC), BusHint: "usb"}, badKnown); res.Status != MatchUnmatched {
			t.Fatalf("bad permanent MAC %q must not match, got %+v", badMAC, res)
		}
	}

	// 2c. All-zero and malformed GUIDs are rejected.
	for _, badGUID := range []string{"{00000000-0000-0000-0000-000000000000}", "not-a-guid", "{11111111-1111-1111-1111-zzzzzzzzzzzz}"} {
		badKnown := []KnownHardwareRecord{{HWID: "hw-bad", HostScope: "host-a", InterfaceGUID: badGUID}}
		if res := MatchHardware("host-a", Observation{InterfaceGUID: badGUID}, badKnown); res.Status != MatchUnmatched {
			t.Fatalf("bad GUID %q must not match, got %+v", badGUID, res)
		}
	}

	// 3. Current MAC alone (no GUID, no perm MAC) -> unmatched.
	r = MatchHardware("host-a", Observation{
		MAC:     strPtr(mac1),
		BusHint: "usb",
	}, known)
	if r.Status != MatchUnmatched {
		t.Fatalf("current MAC alone must stay unmatched, got %+v", r)
	}

	// 4. Permanent MAC without matching bus hint -> unmatched.
	r = MatchHardware("host-a", Observation{
		PermanentMAC: strPtr(mac1),
		BusHint:      "pci",
	}, known)
	if r.Status != MatchUnmatched {
		t.Fatalf("wrong bus hint must stay unmatched, got %+v", r)
	}

	// 5. Same name & reused Linux ifIndex, different hardware -> unmatched.
	r = MatchHardware("host-a", Observation{
		Platform:     "linux",
		IfIndex:      3,
		Name:         "wlan0",
		PermanentMAC: strPtr(mac9),
		BusHint:      "usb",
	}, known)
	if r.Status != MatchUnmatched {
		t.Fatalf("reused name/ifIndex must stay unmatched, got %+v", r)
	}

	// 6. Adapter GUID match fallback.
	r = MatchHardware("host-a", Observation{
		AdapterGUID: "{aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa}",
	}, known)
	if r.Status != MatchMatched || r.MatchedHWID != "hw-1" || r.AllowHWPolicyInherit {
		t.Fatalf("adapter GUID match = %+v", r)
	}

	// 7. Conflicting GUID vs permanent MAC+bus -> MatchConflict (never silent merge or inherit).
	r = MatchHardware("host-a", Observation{
		InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
		PermanentMAC:  strPtr(mac2),
		BusHint:       "pci",
	}, known)
	if r.Status != MatchConflict || !slices.Equal(r.CandidateIDs, []string{"hw-1", "hw-2"}) || r.AllowHWPolicyInherit {
		t.Fatalf("conflict match = %+v", r)
	}

	// 8. Ambiguous duplicate GUID records -> MatchAmbiguous.
	dupKnown := []KnownHardwareRecord{
		{HWID: "hw-a", HostScope: "host-a", InterfaceGUID: "{33333333-3333-3333-3333-333333333333}"},
		{HWID: "hw-b", HostScope: "host-a", InterfaceGUID: "{33333333-3333-3333-3333-333333333333}"},
	}
	r = MatchHardware("host-a", Observation{InterfaceGUID: "{33333333-3333-3333-3333-333333333333}"}, dupKnown)
	if r.Status != MatchAmbiguous || len(r.CandidateIDs) != 2 || r.AllowHWPolicyInherit {
		t.Fatalf("ambiguous GUID match = %+v", r)
	}

	// 9. Ambiguous duplicate perm MAC+bus records -> MatchAmbiguous.
	dupPerm := []KnownHardwareRecord{
		{HWID: "hw-p1", HostScope: "host-a", PermanentMAC: mac7, BusHint: "usb"},
		{HWID: "hw-p2", HostScope: "host-a", PermanentMAC: mac7, BusHint: "usb"},
	}
	r = MatchHardware("host-a", Observation{PermanentMAC: strPtr(mac7), BusHint: "usb"}, dupPerm)
	if r.Status != MatchAmbiguous || len(r.CandidateIDs) != 2 || r.AllowHWPolicyInherit {
		t.Fatalf("ambiguous perm MAC match = %+v", r)
	}

	// 10. Host scope isolation & empty inputs.
	r = MatchHardware("host-c", Observation{InterfaceGUID: "{11111111-1111-1111-1111-111111111111}"}, known)
	if r.Status != MatchUnmatched {
		t.Fatalf("cross-host match must be unmatched, got %+v", r)
	}
	r = MatchHardware("", Observation{InterfaceGUID: "{11111111-1111-1111-1111-111111111111}"}, known)
	if r.Status != MatchUnmatched {
		t.Fatalf("empty host scope must be unmatched, got %+v", r)
	}

	// Runtime identity key keeps IPv4/IPv6 indexes separate and clones LUID.
	luid := uint64(0x1002)
	key := BuildRuntimeIdentityKey("proc-1", Observation{
		Platform:      "windows",
		IfIndex:       7,
		IPv4IfIndex:   7,
		IPv6IfIndex:   9,
		LUID:          &luid,
		InterfaceGUID: "{11111111-1111-1111-1111-111111111111}",
		AdapterGUID:   "{00000000-0000-0000-0000-000000000000}",
	})
	luid = 0x9999
	if key.IPv4IfIndex != 7 || key.IPv6IfIndex != 9 || *key.LUID != 0x1002 || key.AdapterGUID != "" {
		t.Fatalf("BuildRuntimeIdentityKey = %+v", key)
	}
}

func TestProfileMatchAndDuplicateDetection(t *testing.T) {
	profiles := []KnownProfileRecord{
		{ProfileID: "prof-1", HWID: "hw-1", NetworkGUIDHint: "{44444444-4444-4444-4444-444444444444}"},
		{ProfileID: "prof-2", HWID: "hw-2", NetworkGUIDHint: "{55555555-5555-5555-5555-555555555555}"},
		{ProfileID: "prof-3", HWID: "hw-3", NetworkGUIDHint: "{55555555-5555-5555-5555-555555555555}"},
	}

	if got := ProposeProfileMatch(Observation{NetworkGUID: ""}, profiles); got.Status != MatchUnmatched {
		t.Fatalf("empty GUID = %+v", got)
	}
	if got := ProposeProfileMatch(Observation{NetworkGUID: "{00000000-0000-0000-0000-000000000000}"}, profiles); got.Status != MatchUnmatched {
		t.Fatalf("zero GUID = %+v", got)
	}
	if got := ProposeProfileMatch(Observation{NetworkGUID: "bad-guid"}, profiles); got.Status != MatchUnmatched {
		t.Fatalf("bad GUID = %+v", got)
	}
	if got := ProposeProfileMatch(Observation{NetworkGUID: "{44444444-4444-4444-4444-444444444444}"}, profiles); got.Status != MatchMatched || got.ProposedProfile != "prof-1" {
		t.Fatalf("single GUID = %+v", got)
	}
	if got := ProposeProfileMatch(Observation{NetworkGUID: "{55555555-5555-5555-5555-555555555555}"}, profiles); got.Status != MatchAmbiguous || len(got.CandidateIDs) != 2 {
		t.Fatalf("ambiguous GUID = %+v", got)
	}
	if got := ProposeProfileMatch(Observation{NetworkGUID: "{66666666-6666-6666-6666-666666666666}"}, profiles); got.Status != MatchUnmatched {
		t.Fatalf("unmatched GUID = %+v", got)
	}

	dups := DetectDuplicateObservations([]Observation{
		{Name: "eth0", IfIndex: 5, IPv4IfIndex: 5, IPv6IfIndex: 8, LUID: u64Ptr(100), InterfaceGUID: "{11111111-1111-1111-1111-111111111111}", AdapterGUID: "{aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa}", MAC: strPtr("00:00:5e:00:53:01")},
		{Name: "eth1", IfIndex: 5, IPv4IfIndex: 5, IPv6IfIndex: 8, LUID: u64Ptr(100), InterfaceGUID: "{11111111-1111-1111-1111-111111111111}", AdapterGUID: "{aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa}", MAC: strPtr("00:00:5e:00:53:02")},
		{Name: "wlan0", IfIndex: 6, IPv4IfIndex: 6, IPv6IfIndex: 9, LUID: u64Ptr(200)},
	})
	if len(dups) != 6 {
		t.Fatalf("expected 6 separate namespace duplicates, got %+v", dups)
	}
	for _, d := range dups {
		if !d.ConflictingAttributes {
			t.Errorf("expected ConflictingAttributes=true for %+v", d)
		}
	}
}
