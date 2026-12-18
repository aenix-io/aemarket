package gitdb

import (
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// A data repository given as a local path (a bare repository on the same
// volume) is served in process. go-git's default file transport runs the
// git-upload-pack and git-receive-pack programs, which the distroless image
// does not have.
func init() {
	client.InstallProtocol("file", server.DefaultServer)
}
