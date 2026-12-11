package zk

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestRequestFourLetterCommand(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	served := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			served <- err
			return
		}
		defer conn.Close()

		if err := conn.SetDeadline(time.Now().Add(fourLetterReadTimeout)); err != nil {
			served <- err
			return
		}
		var request [4]byte
		if _, err := io.ReadFull(conn, request[:]); err != nil {
			served <- err
			return
		}
		_, err = conn.Write(request[:])
		served <- err
	}()

	got, err := requestFourLetterCommand(listener.Addr().String(), "conf")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if got != "conf" {
		t.Errorf("sent command = %q, want %q", got, "conf")
	}
}

func TestParseMntr(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    mntrResult
		wantErr bool
	}{
		{
			name: "leader",
			input: "zk_version\t3.5.9-83df9301aa5c2a5d284a9940177808c01bc35cef, built on 01/06/2021 19:49 GMT\n" +
				"zk_server_state\tleader\n" +
				"zk_num_alive_connections\t5\n" +
				"zk_avg_latency\t0\n",
			want: mntrResult{
				Version:     "3.5.9",
				Mode:        "leader",
				Connections: 5,
			},
		},
		{
			name: "follower",
			input: "zk_version\t3.5.9-83df9301aa5c2a5d284a9940177808c01bc35cef, built on 01/06/2021 19:49 GMT\n" +
				"zk_server_state\tfollower\n" +
				"zk_num_alive_connections\t4\n" +
				"zk_avg_latency\t0\n",
			want: mntrResult{
				Version:     "3.5.9",
				Mode:        "follower",
				Connections: 4,
			},
		},
		{
			name:    "empty response",
			input:   "",
			wantErr: true,
		},
		{
			name:    "missing version",
			input:   "zk_server_state\tleader\n",
			wantErr: true,
		},
		{
			name:    "missing state",
			input:   "zk_version\t3.5.9\n",
			wantErr: true,
		},
		{
			name: "invalid connections",
			input: "zk_version\t3.5.9\n" +
				"zk_server_state\tleader\n" +
				"zk_num_alive_connections\tinvalid\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMntr(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseMntr() error: %v", err)
			}
			if got != tt.want {
				t.Errorf("parseMntr() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestParseMntrNotWhitelisted(t *testing.T) {
	_, err := parseMntr(
		"mntr is not executed because it is not in the whitelist.\n",
	)
	if !errors.Is(err, errMntrNotWhitelisted) {
		t.Fatalf("got error %v, want %v", err, errMntrNotWhitelisted)
	}
}

func TestParseMntrNotServing(t *testing.T) {
	_, err := parseMntr(
		"This ZooKeeper instance is not currently serving requests.\n",
	)

	if !errors.Is(err, errMntrNotServing) {
		t.Fatalf("got error %v, want %v", err, errMntrNotServing)
	}
}

func TestParseConf(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    confResult
		wantErr bool
	}{
		{
			name:  "server ID and snapshot directory",
			input: "clientPort=2181\ndataDir=/data/zk4/version-2\nserverId=4\n",
			want:  confResult{ServerID: 4, DataDir: "/data/zk4/version-2"},
		},
		{
			name:    "missing server ID",
			input:   "dataDir=/data/zk4/version-2\n",
			wantErr: true,
		},
		{
			name:    "invalid server ID",
			input:   "serverId=invalid\ndataDir=/data/zk4/version-2\n",
			wantErr: true,
		},
		{
			name:    "empty snapshot directory",
			input:   "serverId=4\ndataDir=\n",
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseConf(test.input)
			if test.wantErr {
				if err == nil {
					t.Fatalf("parseConf(%q) succeeded, want an error", test.input)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseConf(%q) error = %v", test.input, err)
			}
			if got != test.want {
				t.Errorf("parseConf(%q) = %+v, want %+v", test.input, got, test.want)
			}
		})
	}
}

func TestShortVersion(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "plain",
			input: "3.5.9",
			want:  "3.5.9",
		},
		{
			name:  "build suffix",
			input: "3.5.9-83df9301aa5c2a5d284a9940177808c01bc35cef, built on 01/06/2021 19:49 GMT",
			want:  "3.5.9",
		},
		{
			name:  "comma suffix",
			input: "3.5.9, built on 01/06/2021 19:49 GMT",
			want:  "3.5.9",
		},
		{
			name:  "whitespace",
			input: "  3.5.9  ",
			want:  "3.5.9",
		},
		{
			name:  "empty",
			input: "",
			want:  "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := shortVersion(tt.input)
			if got != tt.want {
				t.Errorf("shortVersion(%q) = %q, want %q",
					tt.input, got, tt.want)
			}
		})
	}
}

func TestParseCount(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    int
		wantErr bool
	}{
		{name: "zero", input: "0", want: 0},
		{name: "integer", input: "10", want: 10},
		{name: "decimal notation", input: "3.0", wantErr: true},
		{name: "fraction", input: "3.7", wantErr: true},
		{name: "invalid", input: "abc", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "overflow", input: "999999999999999999999999999", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCount("zk_num_alive_connections", tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCount() error: %v", err)
			}
			if got != tt.want {
				t.Errorf("parseCount(%q) = %d, want %d",
					tt.input, got, tt.want)
			}
		})
	}
}
