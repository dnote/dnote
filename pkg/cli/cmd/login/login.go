/* Copyright 2025 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package login

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"

	"github.com/dnote/dnote/pkg/cli/client"
	"github.com/dnote/dnote/pkg/cli/consts"
	"github.com/dnote/dnote/pkg/cli/context"
	"github.com/dnote/dnote/pkg/cli/credentials"
	"github.com/dnote/dnote/pkg/cli/database"
	"github.com/dnote/dnote/pkg/cli/infra"
	"github.com/dnote/dnote/pkg/cli/log"
	"github.com/dnote/dnote/pkg/cli/ui"
	"github.com/spf13/cobra"
)

var example = `
  dnote login

  * Log in without prompts, reading the password from stdin
  printf '%s' "$PASSWORD" | dnote login -u me@example.com --password-stdin`

var usernameFlag, passwordFlag, apiEndpointFlag string
var passwordStdinFlag bool

// NewCmd returns a new login command
func NewCmd(ctx context.DnoteCtx) *cobra.Command {
	cmd := &cobra.Command{
		Use:     "login",
		Short:   "Login to dnote server",
		Example: example,
		PreRunE: preRun,
		RunE:    newRun(ctx),
	}

	f := cmd.Flags()
	f.StringVarP(&usernameFlag, "username", "u", "", "email address for authentication")
	f.StringVarP(&passwordFlag, "password", "p", "", "password for authentication (insecure: use --password-stdin)")
	f.BoolVar(&passwordStdinFlag, "password-stdin", false, "read the password from stdin")
	f.StringVar(&apiEndpointFlag, "apiEndpoint", "", "API endpoint to connect to (defaults to value in config)")

	return cmd
}

// Do dervies credentials on the client side and requests a session token
// from the server. It saves the session as the login that all workspaces
// share.
func Do(ctx context.DnoteCtx, email, password string) error {
	signinResp, err := client.Signin(ctx, email, password)
	if err != nil {
		return fmt.Errorf("requesting session: %w", err)
	}

	if err := credentials.Write(ctx.Paths, credentials.Credentials{
		SessionKey:       signinResp.Key,
		SessionKeyExpiry: signinResp.ExpiresAt,
	}); err != nil {
		return fmt.Errorf("saving session key: %w", err)
	}

	// A session in the database wins over the shared login, so remove it.
	if ctx.DB == nil {
		return nil
	}

	tx, err := ctx.DB.Begin()
	if err != nil {
		return fmt.Errorf("beginning a transaction: %w", err)
	}
	defer tx.Rollback()

	if err := database.DeleteSystem(tx, consts.SystemSessionKey); err != nil {
		return fmt.Errorf("deleting session key: %w", err)
	}
	if err := database.DeleteSystem(tx, consts.SystemSessionKeyExpiry); err != nil {
		return fmt.Errorf("deleting session key expiry: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing a transaction: %w", err)
	}

	return nil
}

func preRun(cmd *cobra.Command, args []string) error {
	if passwordStdinFlag && passwordFlag != "" {
		return infra.Usagef("--password and --password-stdin can't be used together")
	}
	if passwordStdinFlag && usernameFlag == "" {
		return infra.Usagef("--password-stdin requires --username")
	}

	return nil
}

func getUsername() (string, error) {
	if usernameFlag != "" {
		return usernameFlag, nil
	}
	if !ui.IsInteractive() {
		return "", errors.New("not running in a terminal, so pass the email with -u and the password with --password-stdin")
	}

	var email string
	if err := ui.PromptInput("email", &email); err != nil {
		return "", fmt.Errorf("getting email input: %w", err)
	}
	if email == "" {
		return "", errors.New("Email is empty")
	}

	return email, nil
}

// readPasswordStdin reads the password from stdin, without the trailing newline
func readPasswordStdin() (string, error) {
	b, err := io.ReadAll(os.Stdin)
	if err != nil {
		return "", fmt.Errorf("reading stdin: %w", err)
	}

	password := strings.TrimSuffix(string(b), "\n")
	password = strings.TrimSuffix(password, "\r")
	if password == "" {
		return "", errors.New("Password is empty")
	}

	return password, nil
}

func getPassword() (string, error) {
	if passwordStdinFlag {
		return readPasswordStdin()
	}
	if passwordFlag != "" {
		log.Warnf("using --password on the command line is insecure. Use --password-stdin\n")
		return passwordFlag, nil
	}
	if !ui.IsInteractive() {
		return "", errors.New("not running in a terminal, so pass the password with --password-stdin")
	}

	var password string
	if err := ui.PromptPassword("password", &password); err != nil {
		return "", fmt.Errorf("getting password input: %w", err)
	}
	if password == "" {
		return "", errors.New("Password is empty")
	}

	return password, nil
}

func getBaseURL(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parsing url: %w", err)
	}

	if u.Scheme == "" || u.Host == "" {
		return "", nil
	}

	return fmt.Sprintf("%s://%s", u.Scheme, u.Host), nil
}

func getServerDisplayURL(ctx context.DnoteCtx) string {
	baseURL, err := getBaseURL(ctx.APIEndpoint)
	if err != nil {
		return ""
	}

	return baseURL
}

func getGreeting(ctx context.DnoteCtx) string {
	base := "Welcome to Dnote"

	serverURL := getServerDisplayURL(ctx)
	if serverURL == "" {
		return fmt.Sprintf("%s\n", base)
	}

	return fmt.Sprintf("%s (%s)\n", base, serverURL)
}

func newRun(ctx context.DnoteCtx) infra.RunEFunc {
	return func(cmd *cobra.Command, args []string) error {
		// Override APIEndpoint if flag was provided
		if apiEndpointFlag != "" {
			ctx.APIEndpoint = apiEndpointFlag
		}

		greeting := getGreeting(ctx)
		log.Message(greeting)

		email, err := getUsername()
		if err != nil {
			return fmt.Errorf("getting email input: %w", err)
		}

		password, err := getPassword()
		if err != nil {
			return fmt.Errorf("getting password input: %w", err)
		}
		if password == "" {
			return errors.New("Password is empty")
		}

		log.Debug("Logging in with email: %s and password: (length %d)\n", email, len(password))

		err = Do(ctx, email, password)
		if errors.Is(err, client.ErrInvalidLogin) {
			return errors.New("wrong login")
		} else if err != nil {
			return fmt.Errorf("logging in: %w", err)
		}

		log.Success("logged in\n")

		return nil
	}

}
