package installs

import (
	"embed"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

//go:embed templates
var templates embed.FS

// Create makes the folder of a new app, or tool, that already works. user is
// the account that runs the commands of the tool.
func Create(dir, name string, tool bool, user string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 30 || control(name) {
		return "", InputError("choose a name with at most 30 characters")
	}
	id := strings.Join(strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }), "-")
	if err := CheckID(id); err != nil {
		return "", err
	}
	to := filepath.Join(dir, id)
	if exists(to) {
		return "", InputError("there is already a folder " + to)
	}
	kind := "app"
	if tool {
		kind = "tool"
	}
	from, err := fs.Sub(templates, "templates/"+kind)
	if err != nil {
		return "", err
	}
	disk := `["df", "-h", "/"]`
	if runtime.GOOS == "windows" {
		disk = `["powershell", "-NoProfile", "-Command", "Get-PSDrive -PSProvider FileSystem | Format-Table Name, Used, Free"]`
	}
	quote := func(s string) string { b, _ := json.Marshal(s); return string(b) }
	fill := strings.NewReplacer("NAME", quote(name), "USER", quote(user), "DISK", disk)
	return to, fs.WalkDir(from, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, filepath.FromSlash(p)), 0o755)
		}
		b, err := fs.ReadFile(from, p)
		if err != nil {
			return err
		}
		if p == definitionFile {
			b = []byte(fill.Replace(string(b)))
		}
		return os.WriteFile(filepath.Join(to, filepath.FromSlash(p)), b, 0o644)
	})
}
