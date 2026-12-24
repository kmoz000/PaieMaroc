package deviceid

import (
	"errors"
	"os/exec"
	"regexp"
)

var platformUUID = regexp.MustCompile(`"IOPlatformUUID" = "([0-9A-Fa-f-]{36})"`)

func osMachineID() (string, error) {
	out, err := exec.Command("/usr/sbin/ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return "", err
	}
	match := platformUUID.FindSubmatch(out)
	if match == nil {
		return "", errors.New("IOPlatformUUID introuvable")
	}
	return string(match[1]), nil
}
