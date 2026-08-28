package platform

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
)

func makeReparse(link, target string) error {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd", "/C", "mklink", "/J", link, target)
		out, err := cmd.CombinedOutput()
		if err == nil {
			return nil
		}
		if err2 := os.Symlink(target, link); err2 == nil {
			return nil
		} else {
			return fmt.Errorf("junction: %v %s; symlink: %v", err, out, err2)
		}
	}
	return os.Symlink(target, link)
}
