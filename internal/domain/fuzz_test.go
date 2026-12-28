package domain

import "testing"

func FuzzValidateSHA256Hex(f *testing.F) {
	f.Add("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
	f.Add("")
	f.Add("E3B0C44298FC1C149AFBF4C8996FB92427AE41E4649B934CA495991B7852B855")
	f.Add("not-hex")

	f.Fuzz(func(t *testing.T, input string) {
		err := ValidateSHA256Hex(input)
		if err == nil {
			if len(input) != SHA256HexLen {
				t.Fatalf("accepted wrong length %d", len(input))
			}
			for i := 0; i < len(input); i++ {
				c := input[i]
				if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
					t.Fatalf("accepted non-lowercase-hex char %q", c)
				}
			}
		}
	})
}

func FuzzEndpointValidate(f *testing.F) {
	f.Add("example.com", uint16(443), false)
	f.Add("198.51.100.1", uint16(8080), true)
	f.Add("2001:db8::1", uint16(443), true)
	f.Add("", uint16(0), false)

	f.Fuzz(func(t *testing.T, host string, port uint16, isLit bool) {
		ep := Endpoint{Host: host, Port: port, IsLiteralIP: isLit}
		if err := ep.Validate(); err == nil {
			if port == 0 || host == "" || len(host) > MaxEndpointHostLen {
				t.Fatalf("accepted invalid endpoint %+v", ep)
			}
		}
	})
}
