package topology

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadClusterScaleOut(t *testing.T) {
	for _, tt := range []struct {
		name, data string
		wantErr    bool
	}{
		{"valid", "servers:\n  - address: host:11211\n", false},
		{"forbidden servicecode", "servicecode: other\nservers: []\n", true},
		{"forbidden path even empty", "path: ''\nservers: []\n", true},
		{"forbidden zookeeper", "zookeeper: other\nservers: []\n", true},
		{"forbidden global config", "globalConfig: {}\nservers: []\n", true},
		{"unknown nested field", "servers:\n  - address: host:11211\n    typo: x\n", true},
		{"multiple documents", "servers: []\n---\nservers: []\n", true},
		{"duplicate keys", "servers: []\nservers: []\n", true},
		{"empty", "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "add.yml")
			if err := os.WriteFile(file, []byte(tt.data), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := LoadClusterScaleOut(file)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestClusterScaleOutValidate(t *testing.T) {
	ce := &ClusterTopology{ServiceCode: "svc", Path: "/arcus", ZooKeeper: "zk:2181", Servers: []CacheServer{{Address: "old:11211"}}}
	master := CacheServer{Address: "m:11211", Group: &GroupInfo{Name: "g2", Role: "master", Port: 33533}}
	slave := CacheServer{Address: "s:11211", Group: &GroupInfo{Name: "g2", Role: "slave", Port: 33533}}
	ee := *ce
	ee.Servers = []CacheServer{{Address: "old:11211", Group: &GroupInfo{Name: "g1", Role: "master", Port: 33533}}}
	for _, tt := range []struct {
		name     string
		existing *ClusterTopology
		servers  []CacheServer
		wantErr  bool
	}{
		{"community", ce, []CacheServer{{Address: "new:11211"}}, false},
		{"enterprise", &ee, []CacheServer{slave, master}, false},
		{"master only", &ee, []CacheServer{master}, false},
		{"empty", ce, nil, true},
		{"duplicate address", ce, []CacheServer{{Address: "new:11211"}, {Address: "new:11211"}}, true},
		{"edition mismatch", ce, []CacheServer{master}, true},
		{"missing master", &ee, []CacheServer{slave}, true},
		{"two masters", &ee, []CacheServer{master, {Address: "m2:11211", Group: master.Group}}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := (&ClusterScaleOut{Servers: tt.servers}).Validate(tt.existing)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
