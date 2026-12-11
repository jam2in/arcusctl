package cluster

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/jam2in/arcusctl/internal/topology"
)

func TestStartCommandPreservesArguments(t *testing.T) {
	// A literal shell expansion in a path must reach the binary unchanged.
	base := filepath.Join(t.TempDir(), "cache ' $(echo expanded)")
	installPath := filepath.Join(base, "1.16.1")
	bin := filepath.Join(installPath, "bin")
	if err := os.MkdirAll(bin, 0755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(bin, "memcached")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0755); err != nil {
		t.Fatal(err)
	}
	topo := &topology.ClusterTopology{Path: base, ZooKeeper: "zk1:2181,zk2:2181", GlobalConfig: topology.CacheConfig{Options: "-m 64"}}
	server := topology.CacheServer{Address: "host:11211", Config: &topology.CacheConfig{Options: "-v"}}
	command := startCommand(server, topo, "1.16.1")
	out, err := exec.Command("sh", "-c", command).CombinedOutput()
	if err != nil {
		t.Fatalf("start command failed: %v: %s", err, out)
	}
	want := []string{
		"-E", filepath.Join(installPath, "lib/default_engine.so"),
		"-X", filepath.Join(installPath, "lib/ascii_scrub.so"),
		"-X", filepath.Join(installPath, "lib/syslog_logger.so"),
		"-p", "11211", "-P", filepath.Join(installPath, "memcached-11211.pid"),
		"-z", topo.ZooKeeper, "-d", "-m", "64", "-v",
	}
	if got := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n"); !reflect.DeepEqual(got, want) {
		t.Fatalf("arguments = %q, want %q", got, want)
	}
}
