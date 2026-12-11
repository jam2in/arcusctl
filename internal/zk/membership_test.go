package zk

import (
	"reflect"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestParseMembershipConfig(t *testing.T) {
	input := `server.1=10.0.0.1:2888:3888:participant;0.0.0.0:2181
server.2=10.0.0.2:2888:3888:participant;0.0.0.0:2181
server.3=10.0.0.3:2888:3888:participant;0.0.0.0:2181
version=0
`
	want := map[int]member{
		1: {
			MyID:         1,
			Host:         "10.0.0.1",
			QuorumPort:   "2888",
			ElectionPort: "3888",
			ClientHost:   "10.0.0.1",
			ClientPort:   "2181",
		},
		2: {
			MyID:         2,
			Host:         "10.0.0.2",
			QuorumPort:   "2888",
			ElectionPort: "3888",
			ClientHost:   "10.0.0.2",
			ClientPort:   "2181",
		},
		3: {
			MyID:         3,
			Host:         "10.0.0.3",
			QuorumPort:   "2888",
			ElectionPort: "3888",
			ClientHost:   "10.0.0.3",
			ClientPort:   "2181",
		},
	}

	wantServerLines := []string{
		"server.1=10.0.0.1:2888:3888:participant;0.0.0.0:2181",
		"server.2=10.0.0.2:2888:3888:participant;0.0.0.0:2181",
		"server.3=10.0.0.3:2888:3888:participant;0.0.0.0:2181",
	}

	got, err := parseMembershipConfig(input)
	if err != nil {
		t.Fatalf("parseMembershipConfig() error: %v", err)
	}
	if !reflect.DeepEqual(got.Members, want) {
		t.Errorf("parseMembershipConfig() members = %+v, want %+v", got.Members, want)
	}
	if !reflect.DeepEqual(got.ServerLines, wantServerLines) {
		t.Errorf("parseMembershipConfig() server lines = %q, want %q", got.ServerLines, wantServerLines)
	}
	if got.Version != 0 {
		t.Errorf("parseMembershipConfig() version = %d, want 0", got.Version)
	}
}

func TestParseMembershipConfigVersion(t *testing.T) {
	const server = "server.1=10.0.0.1:2888:3888:participant;0.0.0.0:2181\n"

	tests := []struct {
		name        string
		input       string
		wantVersion int64
		wantErr     bool
	}{
		{name: "hexadecimal digits", input: server + "version=100000004\n", wantVersion: 0x100000004},
		{name: "letters are hexadecimal", input: server + "version=1a2f\n", wantVersion: 0x1a2f},
		{name: "before servers", input: "version=10\n" + server, wantVersion: 0x10},
		{name: "surrounding spaces", input: server + "version = 7 \n", wantVersion: 7},
		{name: "missing", input: server, wantErr: true},
		{name: "not hexadecimal", input: server + "version=xyz\n", wantErr: true},
		{name: "empty value", input: server + "version=\n", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMembershipConfig(tt.input)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseMembershipConfig() error: %v", err)
			}
			if got.Version != tt.wantVersion {
				t.Errorf("Version = %#x, want %#x", got.Version, tt.wantVersion)
			}
		})
	}
}

func TestParseMembershipConfigIDs(t *testing.T) {
	tests := []struct {
		name    string
		key     string
		wantID  int
		wantErr bool
	}{
		{name: "minimum", key: "server.1", wantID: 1},
		{name: "maximum", key: "server.255", wantID: 255},
		{name: "invalid format", key: "server.x", wantID: 0, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := tt.key + "=10.0.0.1:2888:3888:participant;0.0.0.0:2181\nversion=0\n"

			got, err := parseMembershipConfig(input)
			if tt.wantErr {
				if err == nil {
					t.Fatal("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseMembershipConfig() error: %v", err)
			}

			member, ok := got.Members[tt.wantID]
			if !ok || len(got.Members) != 1 || member.MyID != tt.wantID {
				t.Errorf(
					"got members %+v, want one member with ID %d",
					got.Members, tt.wantID,
				)
			}
		})
	}
}

func TestParseMembershipConfigErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name: "empty",
		},
		{
			name:  "version only",
			input: "version=0\n",
		},
		{
			name:  "missing equals",
			input: "server.1\n",
		},
		{
			name: "duplicate ID",
			input: "server.1=10.0.0.1:2888:3888;2181\n" +
				"server.1=10.0.0.2:2888:3888;2181\n",
		},
		{
			name:  "invalid member",
			input: "server.1=10.0.0.1:2888:3888;invalid\n",
		},
		{
			name: "invalid member after valid member",
			input: "server.1=10.0.0.1:2888:3888;2181\n" +
				"server.2=invalid\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMembershipConfig(tt.input)
			if err == nil {
				t.Fatal("expected error")
			}
			if got.Members != nil {
				t.Errorf("got partial membership %+v, want nil", got.Members)
			}
		})
	}
}

func TestParseMember(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		wantHost       string
		wantClientHost string
		wantClientPort string
	}{
		{
			name:           "participant with wildcard client host",
			input:          "10.0.0.1:2888:3888:participant;0.0.0.0:2181",
			wantHost:       "10.0.0.1",
			wantClientHost: "10.0.0.1",
			wantClientPort: "2181",
		},
		{
			name:           "observer suffix",
			input:          "10.0.0.1:2888:3888:observer;2181",
			wantHost:       "10.0.0.1",
			wantClientHost: "10.0.0.1",
			wantClientPort: "2181",
		},
		{
			name:           "without role suffix",
			input:          "10.0.0.1:2888:3888;2181",
			wantHost:       "10.0.0.1",
			wantClientHost: "10.0.0.1",
			wantClientPort: "2181",
		},
		{
			name:           "explicit client host and port",
			input:          "10.0.0.1:2888:3888:participant;192.0.2.10:3181",
			wantHost:       "10.0.0.1",
			wantClientHost: "192.0.2.10",
			wantClientPort: "3181",
		},
		{
			name:           "empty client host",
			input:          "10.0.0.1:2888:3888:participant;:2181",
			wantHost:       "10.0.0.1",
			wantClientHost: "10.0.0.1",
			wantClientPort: "2181",
		},
		{
			name:           "IPv6 peer with wildcard client host",
			input:          "[2001:db8::1]:2888:3888:participant;[::]:2181",
			wantHost:       "2001:db8::1",
			wantClientHost: "2001:db8::1",
			wantClientPort: "2181",
		},
		{
			name:           "explicit IPv6 client host",
			input:          "10.0.0.1:2888:3888:participant;[2001:db8::2]:3181",
			wantHost:       "10.0.0.1",
			wantClientHost: "2001:db8::2",
			wantClientPort: "3181",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMember(1, tt.input)
			if err != nil {
				t.Fatalf("parseMember() error: %v", err)
			}

			want := member{
				MyID:         1,
				Host:         tt.wantHost,
				QuorumPort:   "2888",
				ElectionPort: "3888",
				ClientHost:   tt.wantClientHost,
				ClientPort:   tt.wantClientPort,
			}
			if got != want {
				t.Errorf("parseMember() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestParseMemberErrors(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "missing client separator",
			input: "10.0.0.1:2888:3888:participant",
		},
		{
			name:  "missing client port",
			input: "10.0.0.1:2888:3888:participant;",
		},
		{
			name:  "empty peer host",
			input: ":2888:3888:participant;2181",
		},
		{
			name:  "missing peer ports",
			input: "10.0.0.1;2181",
		},
		{
			name:  "invalid role",
			input: "10.0.0.1:2888:3888:invalid;2181",
		},
		{
			name:  "invalid quorum port",
			input: "10.0.0.1:abc:3888:participant;2181",
		},
		{
			name:  "invalid election port",
			input: "10.0.0.1:2888:abc:participant;2181",
		},
		{
			name:  "invalid client port",
			input: "10.0.0.1:2888:3888:participant;abc",
		},
		{
			name:  "malformed client address",
			input: "10.0.0.1:2888:3888:participant;[::1:2181",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := parseMember(1, tt.input); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func TestValidateMemberPort(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "minimum", input: "1"},
		{name: "maximum", input: "65535"},
		{name: "normal", input: "2181"},
		{name: "zero", input: "0", wantErr: true},
		{name: "negative", input: "-1", wantErr: true},
		{name: "too large", input: "65536", wantErr: true},
		{name: "empty", input: "", wantErr: true},
		{name: "non numeric", input: "abc", wantErr: true},
		{name: "decimal", input: "2181.0", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateMemberPort(tt.input)
			if (err != nil) != tt.wantErr {
				t.Errorf("validateMemberPort(%q) error = %v, wantErr %v",
					tt.input, err, tt.wantErr)
			}
		})
	}
}

func TestMemberMatchesServer(t *testing.T) {
	base := member{
		MyID:         1,
		Host:         "10.0.0.1",
		QuorumPort:   "2888",
		ElectionPort: "3888",
		ClientHost:   "10.0.0.1",
		ClientPort:   "2181",
	}

	server := topology.ZKServer{
		MyID:    1,
		Address: "10.0.0.1:2181:2888:3888",
	}

	tests := []struct {
		name   string
		change func(*member)
		want   bool
	}{
		{
			name: "matching",
			want: true,
		},
		{
			name: "different ID",
			change: func(m *member) {
				m.MyID = 2
			},
		},
		{
			name: "different peer host",
			change: func(m *member) {
				m.Host = "10.0.0.2"
			},
		},
		{
			name: "different quorum port",
			change: func(m *member) {
				m.QuorumPort = "2889"
			},
		},
		{
			name: "different election port",
			change: func(m *member) {
				m.ElectionPort = "3889"
			},
		},
		{
			name: "different client host",
			change: func(m *member) {
				m.ClientHost = "10.0.0.2"
			},
		},
		{
			name: "different client port",
			change: func(m *member) {
				m.ClientPort = "2182"
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := base
			if tt.change != nil {
				tt.change(&m)
			}

			got := m.matchesServer(server)
			if got != tt.want {
				t.Errorf("matchesServer() = %v, want %v", got, tt.want)
			}
		})
	}
}
