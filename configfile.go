package talkkonnect

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// configFileMu is held while talkkonnect.xml is read, changed and written back.
var configFileMu sync.Mutex

// validateConfigXML reports why talkkonnect could not start with this configuration.
func validateConfigXML(data []byte) error {
	if len(bytes.TrimSpace(data)) == 0 {
		return errors.New("the configuration is empty")
	}
	var config ConfigStruct
	decoder := xml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&config); err != nil {
		var syntax *xml.SyntaxError
		if errors.As(err, &syntax) {
			return err // names the line itself
		}
		line, _ := decoder.InputPos()
		return fmt.Errorf("near line %d: %w", line, err)
	}
	// Decode stops at the end of the document element
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		text, isText := token.(xml.CharData)
		_, isElement := token.(xml.StartElement)
		if isElement || isText && len(bytes.TrimSpace(text)) > 0 {
			line, _ := decoder.InputPos()
			return fmt.Errorf("line %d: there is more after the end of the document", line)
		}
	}

	for _, account := range config.Accounts.Account {
		if account.Default {
			if strings.TrimSpace(account.ServerAndPort) == "" {
				return fmt.Errorf("account %q is marked default=\"true\" but has no serverandport", account.Name)
			}
			return nil
		}
	}
	return errors.New("no account is marked default=\"true\", talkkonnect could not start with this")
}

// saveConfigFile replaces a configuration file, keeping what it held in a .bak file next
// to it. The new file is complete before it takes the place of the old one, so losing
// power halfway leaves one of the two. Owner and permissions stay, there are passwords
// in it.
func saveConfigFile(path string, original, updated []byte) error {
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if err := writeFileLike(path+".bak", original, info); err != nil {
		return fmt.Errorf("cannot write backup: %w", err)
	}
	tmp := path + ".tmp"
	if err := writeFileLike(tmp, updated, info); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		// a file mounted into a container cannot be replaced, only written
		log.Printf("warn: Cannot Replace %v, Writing It in Place: %v\n", path, err)
		return os.WriteFile(path, updated, info.Mode().Perm())
	}
	return nil
}

// writeFileLike writes a file with the permissions and, when allowed, the owner of another.
func writeFileLike(path string, data []byte, like os.FileInfo) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if uid, gid, ok := fileOwner(like); ok {
		_ = f.Chown(uid, gid)
	}
	err = f.Chmod(like.Mode().Perm())
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func fileOwner(info os.FileInfo) (uid, gid int, ok bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(stat.Uid), int(stat.Gid), true
}
