package cluster

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/topology"
)

func installServers(
	servers []topology.CacheServer,
	basePath string,
	version string,
	localTarPath string,
	edition topology.ClusterEdition,
) ([]topology.CacheServer, error) {
	var installed []topology.CacheServer
	handledHosts := make(map[string]struct{}, len(servers))

	installPath := memcachedInstallPath(basePath, version)
	binaryPath := path.Join(installPath, "bin", "memcached")

	for i, server := range servers {
		host := server.Host()

		if _, ok := handledHosts[host]; ok {
			fmt.Printf("[%d/%d] %s: installation already handled, skipping\n",
				i+1, len(servers), host)
			continue
		}

		exists, err := ssh.FileExists(host, binaryPath)
		if err != nil {
			return installed, fmt.Errorf("check installation on %s: %w", host, err)
		}

		if exists {
			fmt.Printf("[%d/%d] %s: already installed, skipping\n",
				i+1, len(servers), host)
			handledHosts[host] = struct{}{}
			continue
		}

		fmt.Printf("[%d/%d] %s: installing...\n", i+1, len(servers), host)
		installed = append(installed, server)

		if err := installArchive(host, basePath, version, localTarPath, edition); err != nil {
			return installed, fmt.Errorf("install %s: %w", host, err)
		}

		handledHosts[host] = struct{}{}
	}

	return installed, nil
}

func installArchive(
	host string,
	basePath string,
	version string,
	localTarPath string,
	edition topology.ClusterEdition,
) error {
	installPath := memcachedInstallPath(basePath, version)
	sourcePath := path.Join(installPath, "src")

	mkdirCmd := fmt.Sprintf("mkdir -p %s %s", ssh.Quote(installPath), ssh.Quote(sourcePath))
	if err := ssh.Run(host, mkdirCmd); err != nil {
		return fmt.Errorf("mkdir installation paths on %s: %w", host, err)
	}

	remoteTarPath := path.Join(
		installPath,
		fmt.Sprintf("arcus-memcached-%s.tar.gz", version),
	)
	if err := ssh.Copy(localTarPath, host, remoteTarPath); err != nil {
		return fmt.Errorf("copy file to %s: %w", host, err)
	}

	extractCmd := fmt.Sprintf(
		"tar -xzf %s -C %s --strip-components=1",
		ssh.Quote(remoteTarPath),
		ssh.Quote(sourcePath),
	)
	if err := ssh.Run(host, extractCmd); err != nil {
		return fmt.Errorf("extract file on %s: %w", host, err)
	}

	depsScriptPath := path.Join(sourcePath, "deps", "install.sh")

	// arcus-memcached's deps/install.sh builds cyrus-sasl, which on macOS defaults
	// to building the macOS SASL2 Framework and fails. On Darwin targets only,
	// inject --disable-macos-framework into the cyrus-sasl configure line.
	patchCmd := fmt.Sprintf(
		`if [ "$(uname -s)" = "Darwin" ]; then `+
			`sed -i '' 's|$cyrussasl $prefix|$cyrussasl "$prefix --disable-macos-framework"|' %s; `+
			`fi`,
		ssh.Quote(depsScriptPath),
	)
	if err := ssh.Run(host, patchCmd); err != nil {
		return fmt.Errorf("patch deps script on %s: %w", host, err)
	}

	logPath := path.Join(installPath, "install.log")
	if err := ssh.Run(host, ": > "+ssh.Quote(logPath)); err != nil {
		return fmt.Errorf("create %s on %s: %w", logPath, host, err)
	}

	depsCmd := fmt.Sprintf("%s %s", ssh.Quote(depsScriptPath), ssh.Quote(installPath))
	if err := runLogged(host, "installing dependencies", depsCmd, logPath); err != nil {
		return err
	}

	buildCmd := buildCommand(sourcePath, installPath, edition)
	if err := runLogged(host, "building", buildCmd, logPath); err != nil {
		return err
	}

	return nil
}

func runLogged(host string, step string, command string, logPath string) error {
	fmt.Printf("  %s: %s...\n", host, step)
	started := time.Now()

	err := ssh.Run(host, fmt.Sprintf("( %s ) >> %s 2>&1", command, ssh.Quote(logPath)))
	if err == nil {
		fmt.Printf("  %s: %s done (%s)\n", host, step, time.Since(started).Round(time.Second))
		return nil
	}

	tail, _ := ssh.RunOutput(host, "tail -n 20 "+ssh.Quote(logPath))
	fmt.Printf("--- last 20 lines of %s on %s ---\n%s", logPath, host, tail)
	return fmt.Errorf("%s on %s failed: %w; full log: %s on %s", step, host, err, logPath, host)
}

func buildCommand(
	sourcePath string,
	installPath string,
	edition topology.ClusterEdition,
) string {
	options := []string{
		fmt.Sprintf("--prefix=%s", ssh.Quote(installPath)),
		"--enable-zk-integration",
		"--with-zk-reconfig",
		fmt.Sprintf("--with-libevent=%s", ssh.Quote(installPath)),
		fmt.Sprintf("--with-zookeeper=%s", ssh.Quote(installPath)),
	}

	if edition == topology.EnterpriseEdition {
		options = append(options, "--enable-replication")
	}

	return fmt.Sprintf(
		"cd %s && ./configure %s && make && make install",
		ssh.Quote(sourcePath),
		strings.Join(options, " "),
	)
}
