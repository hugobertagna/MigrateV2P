// Command migratev2p runs the MigrateV2P server (vSphere/ESXi → Proxmox VE migration).
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"migratev2p/internal/api"
	"migratev2p/internal/config"
	"migratev2p/internal/store"
	"migratev2p/web"
)

func main() {
	cfgPath := flag.String("config", "migratev2p.json", "fichier de configuration")
	demo := flag.Bool("demo", false, "mode démo : vCenter et Proxmox simulés")
	listen := flag.String("listen", "", "adresse d'écoute (ex. 0.0.0.0:8443)")
	setPW := flag.Bool("set-password", false, "définir l'utilisateur et le mot de passe de l'interface puis quitter")
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("configuration : %v", err)
	}
	if *setPW {
		in := bufio.NewReader(os.Stdin)
		fmt.Print("Utilisateur : ")
		u, _ := in.ReadString('\n')
		fmt.Print("Mot de passe : ")
		p, _ := in.ReadString('\n')
		cfg.UI.User, cfg.UI.PasswordHash = strings.TrimSpace(u), config.HashPassword(strings.TrimSpace(p))
		if err := cfg.Save(*cfgPath); err != nil {
			log.Fatal(err)
		}
		fmt.Println("Enregistré.")
		return
	}
	if *demo {
		cfg.Demo = true
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	dataDir := cfg.DataDir
	if cfg.Demo {
		dataDir = filepath.Join(dataDir, "demo")
	}
	st, err := store.Open(filepath.Join(dataDir, "state.json"))
	if err != nil {
		log.Fatalf("état : %v", err)
	}
	ui, _ := fs.Sub(web.FS, ".")
	newBackend := func(c *config.Config) api.Backend {
		if c.Demo {
			return api.NewDemo(st)
		}
		return api.NewReal(c, st)
	}
	srv := api.NewServer(cfg, *cfgPath, st, ui, newBackend)
	hs := &http.Server{Addr: cfg.Listen, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	mode := ""
	if cfg.Demo {
		mode = " (démo)"
	}
	if cfg.UI.TLSCert != "" {
		log.Printf("MigrateV2P %s%s sur https://%s", api.Version, mode, cfg.Listen)
		log.Fatal(hs.ListenAndServeTLS(cfg.UI.TLSCert, cfg.UI.TLSKey))
	}
	if cfg.UI.PasswordHash == "" {
		log.Printf("Attention : interface sans mot de passe (lancez -set-password)")
	}
	log.Printf("MigrateV2P %s%s sur http://%s", api.Version, mode, cfg.Listen)
	log.Fatal(hs.ListenAndServe())
}
