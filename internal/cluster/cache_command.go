package cluster

import (
	"fmt"

	"github.com/jam2in/arcusctl/internal/ssh"
	"github.com/jam2in/arcusctl/internal/topology"
)

const (
	cacheCommandTemplate = "echo %s | nc -w %d %s %s 2>&1"
	cacheCommandTimeout  = 3
)

func runCacheCommand(server topology.CacheServer, request string) (string, error) {
	cmd := fmt.Sprintf(
		cacheCommandTemplate,
		ssh.Quote(request),
		cacheCommandTimeout,
		ssh.Quote(server.Host()),
		ssh.Quote(listenPort(server.Address)),
	)

	return ssh.RunOutput(server.Host(), cmd)
}
