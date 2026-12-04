package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"
)

// cmdPasswd gives the database's user a new password: random, or read from
// standard input. It changes the user in the database's security database
// (embedded, or through the running server) and then minibird.json.
func cmdPasswd(args []string) (int, error) {
	fs := flag.NewFlagSet("passwd", flag.ContinueOnError)
	fromStdin := fs.Bool("stdin", false, "read the new password from standard input (one line)")
	if err := fs.Parse(args); err != nil {
		return 2, err
	}
	args = fs.Args()
	if err := needArgs(args, 1, "passwd [--stdin] <db.fbdb>"); err != nil {
		return 2, err
	}
	db, err := OpenDB(args[0], false, true)
	if err != nil {
		return 1, err
	}
	var pw string
	if *fromStdin {
		if pw, err = readPassword(os.Stdin); err != nil {
			return 1, err
		}
	} else if pw, err = newPassword(); err != nil {
		return 1, err
	}

	script := fmt.Sprintf("alter user %s password '%s' using plugin Srp;\ncommit;\n",
		db.Cfg.User, strings.ReplaceAll(pw, "'", "''"))
	viaServer := false
	switch err := db.Lock(); {
	case err == nil:
		defer db.Unlock()
		if err := db.prepareRoot(db.Cfg.Port, Listen{}); err != nil {
			return 1, err
		}
		// Embedded, on the database's own security database.
		if err := db.isqlScript(db.secPath(), script); err != nil {
			return 1, fmt.Errorf("changing the password: %w", err)
		}
	case errors.Is(err, errInUse):
		target, err := db.Target()
		if err != nil {
			return 1, err
		}
		// Through the running server, logged in with the current password.
		if err := db.isqlScript(target, script); err != nil {
			return 1, fmt.Errorf("changing the password through the running server: %w", err)
		}
		viaServer = true
	default:
		return 1, err
	}

	db.Cfg.Password = pw
	if err := db.saveConfig(); err != nil {
		if *fromStdin {
			return 1, fmt.Errorf("the password was changed, but saving it in minibird.json failed: %w", err)
		}
		return 1, fmt.Errorf("the password was changed to %s, but saving it in minibird.json failed: %w", pw, err)
	}
	fmt.Printf("Changed the password of %s for %s (saved in minibird.json)\n", db.Cfg.User, args[0])
	if !*fromStdin {
		fmt.Printf("New password: %s\n", pw)
	}
	if viaServer {
		fmt.Println("Programs started by the running server's \"minibird run\" still have the old")
		fmt.Println("password in their environment; new connections need the new one.")
	}
	return 0, nil
}

// readPassword reads one line: the new password.
func readPassword(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	pw := strings.TrimRight(line, "\r\n")
	switch {
	case pw == "":
		return "", errors.New("the new password is empty")
	case strings.IndexFunc(pw, unicode.IsControl) >= 0:
		return "", errors.New("the new password has control characters")
	case len(pw) > 255:
		return "", errors.New("the new password is longer than 255 bytes")
	}
	return pw, nil
}
