package cluster

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/jam2in/arcusctl/internal"
	"github.com/jam2in/arcusctl/internal/topology"
)

type upgradeAction string

const (
	actionSkip      upgradeAction = "skip"
	actionUpgrade   upgradeAction = "upgrade"
	actionDowngrade upgradeAction = "downgrade"
)

type upgradeStep struct {
	Server  topology.CacheServer
	Current string
	Action  upgradeAction
}

func (step upgradeStep) changesVersion() bool {
	return step.Action != actionSkip
}

func actionFor(current, target string) upgradeAction {
	switch compareVersions(current, target) {
	case 0:
		return actionSkip
	case -1:
		return actionUpgrade
	default:
		return actionDowngrade
	}
}

func compareVersions(a, b string) int {
	aParts := strings.Split(strings.TrimSuffix(a, enterpriseVersionSuffix), ".")
	bParts := strings.Split(strings.TrimSuffix(b, enterpriseVersionSuffix), ".")
	for i := 0; i < len(aParts) && i < len(bParts); i++ {
		aNum, aErr := strconv.Atoi(aParts[i])
		bNum, bErr := strconv.Atoi(bParts[i])
		var c int
		if aErr == nil && bErr == nil {
			c = cmp.Compare(aNum, bNum)
		} else {
			c = strings.Compare(aParts[i], bParts[i])
		}
		if c != 0 {
			return c
		}
	}
	return cmp.Compare(len(aParts), len(bParts))
}

func planUpgrade(
	serviceCode string,
	probes []cacheProbe,
	version string,
) ([]upgradeStep, error) {
	var unreachable []error
	steps := make([]upgradeStep, 0, len(probes))

	for _, probe := range probes {
		if probe.Err != nil {
			unreachable = append(unreachable, fmt.Errorf(
				"cache node %s is not responding (%s)",
				probe.Server.Address, internal.RootCauseMessage(probe.Err),
			))
			continue
		}

		steps = append(steps, upgradeStep{
			Server:  probe.Server,
			Current: probe.Version,
			Action:  actionFor(probe.Version, version),
		})
	}

	if len(unreachable) > 0 {
		return nil, fmt.Errorf(
			"upgrade needs every target cache node running: %w; "+
				"start the cache node or check 'arcusctl cluster status %s', "+
				"then run the command again",
			errors.Join(unreachable...), serviceCode,
		)
	}

	return steps, nil
}

func printUpgradePlan(
	out io.Writer,
	serviceCode string,
	edition topology.ClusterEdition,
	version string,
	steps []upgradeStep,
	reversed []string,
) {
	fmt.Fprintf(out, "Arcus cluster %q will be changed to %s.\n\n", serviceCode, version)

	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)

	if edition == topology.EnterpriseEdition {
		fmt.Fprint(w, "GROUP\tROLE\t")
	}
	fmt.Fprintln(w, "ADDRESS\tCURRENT\tTARGET\tACTION")

	for _, step := range steps {
		if edition == topology.EnterpriseEdition {
			fmt.Fprintf(w, "%s\t%s\t", step.Server.Group.Name, step.Server.Group.Role)
		}

		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", step.Server.Address, step.Current, version, step.Action)
	}
	w.Flush()

	fmt.Fprintln(out)
	fmt.Fprintln(out, "Attention:")

	unit := "Cache nodes"
	if edition == topology.EnterpriseEdition {
		unit = "Replication groups"
	}
	fmt.Fprintf(out,
		"  - %s are changed one after another with no wait between them. "+
			"Wait and check the cluster yourself before changing more.\n", unit)

	if edition != topology.EnterpriseEdition {
		return
	}

	for _, group := range reversed {
		fmt.Fprintf(out,
			"  - group %s: roles are reversed from the topology; they will be switched back.\n", group)
	}

	for _, group := range masterOnlyGroupsChangingVersion(steps) {
		fmt.Fprintf(out,
			"  - Group %q has no slave. Its data will be lost when the master is restarted.\n", group)
	}
}

func masterOnlyGroupsChangingVersion(steps []upgradeStep) []string {
	var groups []string
	for _, group := range groupSteps(steps) {
		if len(group) == 1 && group[0].changesVersion() {
			groups = append(groups, group[0].Server.Group.Name)
		}
	}
	return groups
}

func stepsChangingVersion(steps []upgradeStep) []upgradeStep {
	var changing []upgradeStep
	for _, step := range steps {
		if step.changesVersion() {
			changing = append(changing, step)
		}
	}
	return changing
}
