package store

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
	"go.yaml.in/yaml/v3"
)

const (
	metaYAML     = "meta.yaml"
	topologyYAML = "topology.yaml"
)

type ZKMeta struct {
	Name       string    `yaml:"name"`
	Version    string    `yaml:"version"`
	DeployedAt time.Time `yaml:"deployed_at"`
}

type ClusterMeta struct {
	ServiceCode  string            `yaml:"servicecode"`
	NodeVersions map[string]string `yaml:"node_versions"`
	DeployedAt   time.Time         `yaml:"deployed_at"`
}

func SaveZK(ensembleName string, version string, topologyData []byte) error {
	dir := zkDir(ensembleName)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	meta := ZKMeta{
		Name:       ensembleName,
		Version:    version,
		DeployedAt: time.Now(),
	}
	metaData, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(dir, metaYAML), metaData, 0644); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, topologyYAML), topologyData, 0644)
}

func LoadZKMeta(ensembleName string) (*ZKMeta, error) {
	data, err := os.ReadFile(filepath.Join(zkDir(ensembleName), metaYAML))
	if err != nil {
		return nil, err
	}

	var meta ZKMeta
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return nil, err
	}

	return &meta, nil
}

func LoadZKTopology(ensembleName string) (*topology.ZKTopology, error) {
	data, err := os.ReadFile(filepath.Join(zkDir(ensembleName), topologyYAML))
	if err != nil {
		return nil, err
	}

	var topo topology.ZKTopology
	if err := yaml.Unmarshal(data, &topo); err != nil {
		return nil, err
	}

	return &topo, nil
}

func SaveZKTopology(ensembleName string, topo *topology.ZKTopology) error {
	data, err := yaml.Marshal(topo)
	if err != nil {
		return err
	}

	return replaceFileAtomically(filepath.Join(zkDir(ensembleName), topologyYAML), data)
}

func ZKExists(ensembleName string) bool {
	_, err := os.Stat(filepath.Join(zkDir(ensembleName), metaYAML))
	return err == nil
}

func DeleteZK(ensembleName string) error {
	return os.RemoveAll(zkDir(ensembleName))
}

func ListZK() ([]string, error) {
	dir := zkBaseDir()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() && ZKExists(e.Name()) {
			names = append(names, e.Name())
		}
	}

	return names, nil
}

func SaveCluster(
	serviceCode string,
	nodeVersions map[string]string,
	topologyData []byte,
) error {
	dir := clusterDir(serviceCode)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	meta := ClusterMeta{
		ServiceCode:  serviceCode,
		NodeVersions: nodeVersions,
		DeployedAt:   time.Now(),
	}
	if err := SaveClusterMeta(&meta); err != nil {
		return err
	}

	return os.WriteFile(filepath.Join(dir, topologyYAML), topologyData, 0644)
}

func SaveClusterMeta(meta *ClusterMeta) error {
	data, err := yaml.Marshal(meta)
	if err != nil {
		return err
	}

	return replaceFileAtomically(filepath.Join(clusterDir(meta.ServiceCode), metaYAML), data)
}

func DeleteCluster(serviceCode string) error {
	return os.RemoveAll(clusterDir(serviceCode))
}

func LoadClusterMeta(serviceCode string) (*ClusterMeta, error) {
	data, err := os.ReadFile(filepath.Join(clusterDir(serviceCode), metaYAML))
	if err != nil {
		return nil, err
	}

	var meta ClusterMeta
	if err := yaml.Unmarshal(data, &meta); err != nil {
		return nil, err
	}

	return &meta, nil
}

func LoadClusterTopology(serviceCode string) (*topology.ClusterTopology, error) {
	data, err := os.ReadFile(filepath.Join(clusterDir(serviceCode), topologyYAML))
	if err != nil {
		return nil, err
	}

	var topo topology.ClusterTopology
	if err := yaml.Unmarshal(data, &topo); err != nil {
		return nil, err
	}

	return &topo, nil
}

func ClusterExists(serviceCode string) bool {
	_, err := os.Stat(filepath.Join(clusterDir(serviceCode), metaYAML))
	return err == nil
}

func ListCluster() ([]string, error) {
	dir := clusterBaseDir()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() && ClusterExists(e.Name()) {
			names = append(names, e.Name())
		}
	}

	return names, nil
}

func zkBaseDir() string {
	return filepath.Join(internal.Config.Home, "clusters", "zookeeper")
}

func zkDir(ensembleName string) string {
	return filepath.Join(zkBaseDir(), ensembleName)
}

func clusterBaseDir() string {
	return filepath.Join(internal.Config.Home, "clusters", "arcus")
}

func clusterDir(serviceCode string) string {
	return filepath.Join(clusterBaseDir(), serviceCode)
}

func SaveClusterTopology(serviceCode string, topo *topology.ClusterTopology) error {
	data, err := yaml.Marshal(topo)
	if err != nil {
		return err
	}

	return replaceFileAtomically(filepath.Join(clusterDir(serviceCode), topologyYAML), data)
}

func replaceFileAtomically(
	path string,
	data []byte,
) error {
	mode := os.FileMode(0644)
	info, err := os.Stat(path)
	if err == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		// Cleanup is best effort and must not mask the save error.
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
	}()

	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write temporary file for %s: %w", path, err)
	}
	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("set permissions of temporary file for %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync temporary file for %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary file for %s: %w", path, err)
	}
	return os.Rename(tmp.Name(), path)
}
