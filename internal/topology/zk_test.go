package topology

import (
	"strings"
	"testing"
)

func TestZKScaleOut_Validate(t *testing.T) {
	tests := []struct {
		name    string
		servers []ZKServer
		wantErr string
	}{
		{
			name: "valid servers",
			servers: []ZKServer{
				{MyID: 4, Address: "10.0.0.4:2181:2888:3888"},
				{MyID: 5, Address: "zk5.example.com:2181:2888:3888", Config: &ZKConfig{DataLogDir: "/data/txlog"}},
			},
		},
		{
			name:    "port boundaries",
			servers: []ZKServer{{MyID: 4, Address: "10.0.0.4:1:65535:3888"}},
		},
		{
			name:    "no servers",
			wantErr: "no servers defined",
		},
		{
			name:    "empty servers",
			servers: []ZKServer{},
			wantErr: "no servers defined",
		},
		{
			name: "duplicate myid",
			servers: []ZKServer{
				{MyID: 4, Address: "10.0.0.4:2181:2888:3888"},
				{MyID: 4, Address: "10.0.0.5:2181:2888:3888"},
			},
			wantErr: "duplicate myid: 4",
		},
		{
			name: "duplicate address",
			servers: []ZKServer{
				{MyID: 4, Address: "10.0.0.4:2181:2888:3888"},
				{MyID: 5, Address: "10.0.0.4:2181:2888:3888"},
			},
			wantErr: "duplicate address: 10.0.0.4:2181:2888:3888",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &ZKScaleOut{Servers: test.servers}
			err := topo.Validate()
			if test.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Errorf("Validate() error = %v, want containing %q", err, test.wantErr)
			}
		})
	}
}

func TestZKScaleOut_ValidateAddress(t *testing.T) {
	tests := []struct {
		name    string
		address string
		wantErr string
	}{
		{name: "empty address", address: "", wantErr: "invalid address"},
		{name: "missing port", address: "host:2181:2888", wantErr: "invalid address"},
		{name: "extra field", address: "host:2181:2888:3888:4888", wantErr: "invalid address"},
		{name: "empty host", address: ":2181:2888:3888", wantErr: "invalid address"},
		{name: "blank host", address: " :2181:2888:3888", wantErr: "invalid address"},
		{name: "empty client port", address: "host::2888:3888", wantErr: "invalid port"},
		{name: "nonnumeric quorum port", address: "host:2181:abc:3888", wantErr: "invalid port"},
		{name: "zero election port", address: "host:2181:2888:0", wantErr: "invalid port"},
		{name: "negative port", address: "host:-1:2888:3888", wantErr: "invalid port"},
		{name: "port above range", address: "host:2181:65536:3888", wantErr: "invalid port"},
		{name: "overflowing port", address: "host:2181:2888:999999999999999999999", wantErr: "invalid port"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			topo := &ZKScaleOut{Servers: []ZKServer{{MyID: 4, Address: test.address}}}
			err := topo.Validate()
			if err == nil || !strings.Contains(err.Error(), test.wantErr) || !strings.Contains(err.Error(), "server 4:") {
				t.Errorf("Validate() error = %v, want server 4 and %q", err, test.wantErr)
			}
		})
	}
}
