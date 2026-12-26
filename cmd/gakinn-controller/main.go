package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"time"

	"github.com/powerpower2005/gakinn/internal/controller"
	"github.com/powerpower2005/gakinn/internal/i18n"
	"github.com/powerpower2005/gakinn/internal/kube"
)

func main() {
	lang := i18n.Environment()
	flags := flag.NewFlagSet("gakinn-controller", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.Usage = func() {}
	path := flags.String("config", "/etc/gakinn/config.yaml", lang.Text("controller settings"))
	once := flags.Bool("once", false, lang.Text("run one reconciliation"))
	if err := flags.Parse(os.Args[1:]); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			log.Fatal(lang.Message(err))
		}
		if lang == i18n.Korean {
			fmt.Println("사용법: gakinn-controller [--config FILE] [--once]")
			fmt.Printf("  --config FILE  컨트롤러 설정 파일 (기본값 %s)\n  --once         동기화를 한 번만 실행합니다\n", flags.Lookup("config").DefValue)
			return
		} else {
			fmt.Println("Usage: gakinn-controller [--config FILE] [--once]")
		}
		flags.SetOutput(os.Stdout)
		flags.PrintDefaults()
		return
	}
	cl, e := kube.InCluster(os.Getenv("POD_NAMESPACE"))
	if e != nil {
		log.Fatal(lang.Message(e))
	}
	runner := controller.Runner{Language: lang, Cluster: cl, StateName: os.Getenv("GAKINN_STATE"), Installation: os.Getenv("GAKINN_INSTALLATION")}
	runner.Reload = func() (controller.Config, error) {
		if name := os.Getenv("GAKINN_CONFIG"); name != "" {
			cm, err := cl.State(name, nil)
			if err != nil {
				return controller.Config{}, err
			}
			return controller.Parse(cm.Data["config.yaml"])
		}
		return controller.Read(*path)
	}
	if runner.Installation == "" {
		log.Fatal(lang.Text("missing installation identity"))
	}
	for {
		runner.Config, e = controller.Read(*path)
		if e != nil {
			log.Fatal(lang.Message(e))
		}
		e = runner.Run()
		if e != nil {
			log.Print(lang.Message(e))
		}
		if *once {
			if e != nil {
				os.Exit(1)
			}
			return
		}
		time.Sleep(runner.Config.Sync.Interval)
	}
}
