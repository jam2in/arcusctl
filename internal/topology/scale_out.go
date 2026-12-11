package topology

import (
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

// ClusterScaleOut contains additions only; cluster settings come from the saved topology.
type ClusterScaleOut struct {
	Servers []CacheServer `yaml:"servers"`
}

func LoadClusterScaleOut(filename string) (*ClusterScaleOut, error) {
	f, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	decoder := yaml.NewDecoder(f)
	decoder.KnownFields(true)
	var additions ClusterScaleOut
	if err := decoder.Decode(&additions); err != nil {
		return nil, fmt.Errorf("read scale-out topology: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return nil, fmt.Errorf("scale-out file must contain exactly one YAML document")
	}
	return &additions, nil
}

func (additions *ClusterScaleOut) Validate(existing *ClusterTopology) error {
	proposed := *existing
	proposed.Servers = additions.Servers
	if err := proposed.Validate(); err != nil {
		return err
	}
	want, err := existing.Edition()
	if err != nil {
		return err
	}
	got, err := proposed.Edition()
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("cache nodes in the scale-out file are for the %s edition but the Arcus cluster is %s; changing the edition is not supported", got, want)
	}
	return nil
}
