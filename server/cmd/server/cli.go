package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"

	"golang.org/x/term"

	"gettako.dev/tako/internal/config"
	"gettako.dev/tako/internal/store"
)

const cliUsage = `Usage:
  tako-server                              run the server
  tako-server user reset-password <email>  set a new password and sign the user out everywhere
      --generate                           make a random password and print it once`

// runCLI handles the subcommands. It returns the process exit code.
func runCLI(args []string, stdout, stderr io.Writer) int {
	if len(args) >= 2 && args[0] == "user" && args[1] == "reset-password" {
		return resetPasswordCmd(args[2:], stdout, stderr)
	}
	fmt.Fprintln(stderr, cliUsage)
	return 2
}

func resetPasswordCmd(args []string, stdout, stderr io.Writer) int {
	var email string
	generate := false
	for _, a := range args {
		switch {
		case a == "--generate":
			generate = true
		case email == "" && a != "" && a[0] != '-':
			email = a
		default:
			fmt.Fprintln(stderr, cliUsage)
			return 2
		}
	}
	if email == "" {
		fmt.Fprintln(stderr, cliUsage)
		return 2
	}

	var password string
	if generate {
		p, err := randomPassword(20)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		password = p
	} else {
		fd := int(os.Stdin.Fd())
		if !term.IsTerminal(fd) {
			fmt.Fprintln(stderr, "error: no terminal to read the password from; run with docker exec -it, or pass --generate")
			return 1
		}
		first, err := readHidden(fd, "New password: ", stderr)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		second, err := readHidden(fd, "Repeat password: ", stderr)
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return 1
		}
		if first != second {
			fmt.Fprintln(stderr, "error: passwords do not match")
			return 1
		}
		password = first
	}

	database, err := store.OpenDB(config.Load().DBPath)
	if err != nil {
		fmt.Fprintln(stderr, "error: open database:", err)
		return 1
	}
	defer database.Close()

	revoked, err := store.ResetUserPassword(context.Background(), database, email, password)
	if err != nil {
		if errors.Is(err, store.ErrUserNotFound) {
			fmt.Fprintf(stderr, "error: no user with email %q\n", email)
		} else {
			fmt.Fprintln(stderr, "error:", err)
		}
		return 1
	}
	fmt.Fprintf(stdout, "Password reset for %s. %d session(s) signed out.\n", email, revoked)
	if generate {
		fmt.Fprintf(stdout, "New password: %s\n", password)
	}
	return 0
}

func readHidden(fd int, prompt string, w io.Writer) (string, error) {
	fmt.Fprint(w, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(w)
	return string(b), err
}

func randomPassword(n int) (string, error) {
	const alphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	out := make([]byte, n)
	for i := range out {
		idx, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		out[i] = alphabet[idx.Int64()]
	}
	return string(out), nil
}
