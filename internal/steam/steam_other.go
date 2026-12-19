//go:build !windows

package steam

import "errors"

// Open is only implemented on Windows, where the game ships steam_api64.dll.
func Open(installDir, appID string) (*Ticket, error) {
	return nil, errors.New("Steam tickets are only supported on Windows")
}

func (t *Ticket) Close() {}
