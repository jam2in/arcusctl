package topology

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadZKScaleOut(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    *ZKScaleOut
		wantErr bool
	}{
		{
			name: "servers and per-server config",
			input: `servers:
  - myid: 4
    address: 192.0.2.14:2181:2888:3888
  - myid: 5
    address: 192.0.2.15:2181:2888:3888
    config:
      dataLogDir: /data/txlog
      properties:
        autopurge.snapRetainCount: "5"
`,
			want: &ZKScaleOut{Servers: []ZKServer{
				{MyID: 4, Address: "192.0.2.14:2181:2888:3888"},
				{MyID: 5, Address: "192.0.2.15:2181:2888:3888", Config: &ZKConfig{
					DataLogDir: "/data/txlog",
					Properties: map[string]string{"autopurge.snapRetainCount": "5"},
				}},
			}},
		},
		{name: "empty input is loaded without validation", input: "", want: &ZKScaleOut{}},
		{name: "malformed YAML", input: "servers: [", wantErr: true},
		{name: "invalid myid type", input: "servers:\n  - myid: invalid\n", wantErr: true},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "scale-out.yaml")
			if err := os.WriteFile(path, []byte(test.input), 0600); err != nil {
				t.Fatal(err)
			}

			got, err := LoadZKScaleOut(path)
			if test.wantErr {
				if err == nil || got != nil {
					t.Fatalf("LoadZKScaleOut() = %v, %v, want nil and an error", got, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("LoadZKScaleOut() error = %v", err)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("LoadZKScaleOut() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestLoadZKScaleOut_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")
	got, err := LoadZKScaleOut(path)
	if got != nil || !errors.Is(err, os.ErrNotExist) {
		t.Errorf("LoadZKScaleOut() = %v, %v, want nil and os.ErrNotExist", got, err)
	}
}
