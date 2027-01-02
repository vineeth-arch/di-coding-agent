package main

import (
	"fmt"
	"io"

	configloader "github.com/gluonfield/jaz/backend/internal/config"
	sqlitestore "github.com/gluonfield/jaz/backend/internal/storage/sqlite"
)

func runBackup(args []string, out io.Writer) error {
	list := len(args) == 1 && args[0] == "list"
	if !list && (len(args) != 2 || args[0] != "restore") {
		return fmt.Errorf("usage: jaz backup list\n       jaz backup restore <id>")
	}
	cfg, err := configloader.Load()
	if err != nil {
		return err
	}
	if !list {
		saved, err := sqlitestore.RestoreBackup(cfg.Jaz.Root, args[1])
		if err != nil {
			return err
		}
		fmt.Fprintf(out, "Restored backup %s. The replaced data is in %s\n", args[1], saved)
		return nil
	}
	backups, err := sqlitestore.ListBackups(cfg.Jaz.Root)
	if err != nil {
		return err
	}
	if len(backups) == 0 {
		fmt.Fprintln(out, "No backups yet.")
	}
	for _, b := range backups {
		fmt.Fprintf(out, "%s  made %s, before the update from data version %d to %d\n", b.ID, b.CreatedAt, b.FromVersion, b.ToVersion)
	}
	return nil
}
