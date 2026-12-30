package talkkonnect

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"
	"html/template"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const configTemplate = `<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>Talkkonnect Configuration Editor</title>
    <style>
        body {
            font-family: 'Inter', -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
            margin: 0;
            padding: 0;
            background-color: #0f172a;
            color: #e2e8f0;
            display: flex;
            justify-content: center;
            align-items: center;
            min-height: 100vh;
        }

        .container {
            width: 90%;
            max-width: 1000px;
            background: rgba(30, 41, 59, 0.7);
            backdrop-filter: blur(10px);
            padding: 30px;
            border-radius: 12px;
            box-shadow: 0 10px 30px rgba(0, 0, 0, 0.5);
            border: 1px solid #334155;
            display: flex;
            flex-direction: column;
            gap: 20px;
            height: 90vh;
            box-sizing: border-box;
        }

        h1 {
            margin: 0;
            font-size: 24px;
            font-weight: 600;
            color: #f8fafc;
            text-shadow: 0 2px 4px rgba(0, 0, 0, 0.3);
            display: flex;
            align-items: center;
            justify-content: space-between;
        }

        .status {
            font-size: 14px;
            padding: 8px 16px;
            border-radius: 6px;
            font-weight: 500;
        }

        .status.success {
            background-color: rgba(16, 185, 129, 0.2);
            color: #10b981;
            border: 1px solid rgba(16, 185, 129, 0.3);
        }

        .status.error {
            background-color: rgba(239, 68, 68, 0.2);
            color: #ef4444;
            border: 1px solid rgba(239, 68, 68, 0.3);
        }

        form {
            display: flex;
            flex-direction: column;
            flex-grow: 1;
            gap: 15px;
        }

        textarea {
            flex-grow: 1;
            width: 100%;
            padding: 20px;
            font-family: 'Fira Code', 'Courier New', Courier, monospace;
            font-size: 14px;
            line-height: 1.5;
            border-radius: 8px;
            border: 1px solid #475569;
            background-color: #1e293b;
            color: #cbd5e1;
            resize: none;
            box-sizing: border-box;
            outline: none;
            transition: border-color 0.2s, box-shadow 0.2s;
        }

        textarea:focus {
            border-color: #3b82f6;
            box-shadow: 0 0 0 3px rgba(59, 130, 246, 0.2);
        }

        .actions {
            display: flex;
            justify-content: flex-end;
            align-items: center;
        }

        button {
            padding: 12px 24px;
            font-size: 16px;
            font-weight: 600;
            color: white;
            background: linear-gradient(135deg, #3b82f6, #2563eb);
            border: none;
            border-radius: 6px;
            cursor: pointer;
            transition: transform 0.1s, box-shadow 0.2s;
            box-shadow: 0 4px 6px rgba(37, 99, 235, 0.3);
        }

        button:hover {
            transform: translateY(-1px);
            box-shadow: 0 6px 10px rgba(37, 99, 235, 0.4);
        }

        button:active {
            transform: translateY(1px);
            box-shadow: 0 2px 4px rgba(37, 99, 235, 0.3);
        }
    </style>
</head>
<body>
    <div class="container">
        <h1>
            Talkkonnect XML Configuration
            {{if .Message}}
                <span class="status {{.StatusType}}">{{.Message}}</span>
            {{end}}
        </h1>
        <form action="/config" method="POST">
            <input type="hidden" name="version" value="{{.Version}}">
            <textarea name="xmlcontent" spellcheck="false">{{.Content}}</textarea>
            <div class="actions">
                <button type="submit">Save Configuration</button>
            </div>
        </form>
    </div>
</body>
</html>
`

type configPageData struct {
	Content    string
	Version    string // of the file the content was made from
	Message    string
	StatusType string // "success" or "error"
}

var configPage = template.Must(template.New("config").Parse(configTemplate))

func (b *Talkkonnect) httpConfig(w http.ResponseWriter, r *http.Request) {
	if !remoteControlHTTPClientIPAllowed(r) {
		log.Printf("error: HTTP config UI request from %q rejected by remote control network ACL\n", r.RemoteAddr)
		http.Error(w, "403 forbidden: client address not allowed by remote control network ACL", http.StatusForbidden)
		return
	}

	if !configEditorAllowed(w, r) {
		return
	}

	status := http.StatusOK
	var data configPageData
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		content, err := os.ReadFile(ConfigXMLFile)
		if err != nil {
			status = http.StatusInternalServerError
			data.Message, data.StatusType = "Failed to read config file: "+err.Error(), "error"
		}
		data.Content, data.Version = string(content), configVersion(content)
	case http.MethodPost:
		// Without this any web page open in a browser that can reach us could send one.
		if err := http.NewCrossOriginProtection().Check(r); err != nil {
			log.Printf("error: HTTP config change from %q rejected, it comes from another web site\n", r.RemoteAddr)
			http.Error(w, "403 forbidden: "+err.Error(), http.StatusForbidden)
			return
		}
		data, status = b.saveWebConfig(r)
	default:
		w.Header().Set("Allow", "GET, HEAD, POST")
		http.Error(w, "405 method not allowed", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store") // there are passwords in it
	w.Header().Set("X-Frame-Options", "DENY")
	w.WriteHeader(status)
	if err := configPage.Execute(w, data); err != nil {
		log.Println("error: Failed to execute template:", err)
	}
}

// configEditorAllowed asks for the login in <configeditor>. Until a password is set there
// the editor only works from the device itself: the config holds the passwords of
// everything else. When it returns false the request was answered.
func configEditorAllowed(w http.ResponseWriter, r *http.Request) bool {
	login := Config().Global.Software.RemoteControl.ConfigEditor
	if login.Password == "" {
		if requestFromThisDevice(r) {
			return true
		}
		log.Printf("warn: HTTP config UI request from %q refused, no password is set in <configeditor>\n", r.RemoteAddr)
		http.Error(w, "403 forbidden: the config editor has no password, so it only works from the device itself.\n\n"+
			"To use it from here, add this inside <remotecontrol> in "+filepath.Base(ConfigXMLFile)+" on the device and restart talkkonnect:\n\n"+
			"<configeditor>\n  <username>admin</username>\n  <password>your password</password>\n</configeditor>", http.StatusForbidden)
		return false
	}

	username, password, given := r.BasicAuth()
	// hashes have the same length, so the time taken tells nothing about the login
	usernameHash, wantUsername := sha256.Sum256([]byte(username)), sha256.Sum256([]byte(login.Username))
	passwordHash, wantPassword := sha256.Sum256([]byte(password)), sha256.Sum256([]byte(login.Password))
	if given && subtle.ConstantTimeCompare(usernameHash[:], wantUsername[:])&subtle.ConstantTimeCompare(passwordHash[:], wantPassword[:]) == 1 {
		return true
	}
	if given {
		log.Printf("warn: HTTP config UI login from %q failed\n", r.RemoteAddr)
		time.Sleep(configLoginDelay)
	}
	w.Header().Set("WWW-Authenticate", `Basic realm="talkkonnect config", charset="UTF-8"`)
	http.Error(w, "401 unauthorized: wrong or missing username and password", http.StatusUnauthorized)
	return false
}

// configLoginDelay slows down guessing.
var configLoginDelay = time.Second

// requestFromThisDevice is false for what a reverse proxy on this device passes on.
func requestFromThisDevice(r *http.Request) bool {
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip"} {
		if r.Header.Get(header) != "" {
			return false
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	return err == nil && net.ParseIP(host).IsLoopback()
}

// configVersion identifies the content of the file a page was made from.
func configVersion(content []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(content))
}

// saveWebConfig saves and applies a posted configuration. The file is only touched once
// it is known that talkkonnect can start with it. When it is not saved the page shows
// what was posted, so that no work is lost.
func (b *Talkkonnect) saveWebConfig(r *http.Request) (configPageData, int) {
	if err := r.ParseForm(); err != nil {
		return configPageData{Message: "Not saved, failed to parse form: " + err.Error(), StatusType: "error"}, http.StatusBadRequest
	}
	// browsers send the lines of a textarea with CRLF
	content := strings.ReplaceAll(r.FormValue("xmlcontent"), "\r\n", "\n")
	version := r.FormValue("version")
	fail := func(status int, message string) (configPageData, int) {
		log.Println("error: Config from web interface not saved: " + message)
		return configPageData{Content: content, Version: version, Message: "Not saved: " + message, StatusType: "error"}, status
	}

	configFileMu.Lock()
	defer configFileMu.Unlock()

	original, err := os.ReadFile(ConfigXMLFile)
	if err != nil {
		return fail(http.StatusInternalServerError, err.Error())
	}
	updated := []byte(content)
	if bytes.Contains(original, []byte("\r\n")) {
		updated = []byte(strings.ReplaceAll(content, "\n", "\r\n"))
	}
	if err := validateConfigXML(updated); err != nil {
		return fail(http.StatusBadRequest, err.Error())
	}
	if current := configVersion(original); version != "" && version != current && !bytes.Equal(updated, original) {
		version = current
		return fail(http.StatusConflict, "the file was changed by someone else since you opened this page. Save again to overwrite that change, or copy your text and reload the page")
	}
	if err := saveConfigFile(ConfigXMLFile, original, updated); err != nil {
		return fail(http.StatusInternalServerError, err.Error())
	}
	log.Println("info: Received and updated Talkkonnect config from web interface.")

	data := configPageData{Content: string(updated), Version: configVersion(updated)}
	if err := readxmlconfig(ConfigXMLFile, true); err != nil {
		log.Println("error: Reload failed after saving web config:", err)
		data.Message, data.StatusType = "Saved, but not applied: "+err.Error(), "error"
		return data, http.StatusInternalServerError
	}
	data.Message, data.StatusType = "Saved and applied. Accounts, audio devices and hardware change after a restart.", "success"
	return data, http.StatusOK
}
