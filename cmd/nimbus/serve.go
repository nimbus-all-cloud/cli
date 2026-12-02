package main

import (
	"github.com/nimbus-all-cloud/emulator/pkg/app"
)

const serveUsage = `nimbus serve
      Start the Nimbus gateway server (equivalent to nimbus-server).`

func init() {
	registerCommand("serve", serveUsage, func(_ []string) int {
		return app.RunMain()
	})
}
