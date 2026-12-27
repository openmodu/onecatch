//go:build android || ios

package app

import (
	"log"

	"github.com/dyike/keel/gio/app"
	"github.com/openmodu/onecatch/internal/app/mobile"
)

func Run() {
	root, err := app.DataDir()
	if err != nil {
		log.Fatal(err)
	}
	mobile.Run(root)
}
