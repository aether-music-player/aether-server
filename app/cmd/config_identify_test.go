package cmd

import "testing"

func TestIdentifyFingerprintWorkersFromConfig(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want int
	}{
		"default": {body: "", want: 0},
		"set":     {body: "Identify:\n  FingerprintWorkers: 3\n", want: 3},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := getAppCfg(writeCfg(t, tc.body), true)
			if err != nil {
				t.Fatalf("getAppCfg: %v", err)
			}
			if cfg.Identify.FingerprintWorkers != tc.want {
				t.Fatalf("FingerprintWorkers = %d, want %d", cfg.Identify.FingerprintWorkers, tc.want)
			}
		})
	}
}
