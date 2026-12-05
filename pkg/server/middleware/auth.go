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

package middleware

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/dnote/dnote/pkg/server/app"
	"github.com/dnote/dnote/pkg/server/context"
	"github.com/dnote/dnote/pkg/server/database"
	"github.com/dnote/dnote/pkg/server/helpers"
	"github.com/dnote/dnote/pkg/server/log"
	"gorm.io/gorm"
)

// AuthParams is the params for the authentication middleware
type AuthParams struct {
	RedirectGuestsToLogin bool
	// AllowGuests lets requests without a session through without a user.
	AllowGuests bool
	// APITokenScopes lets requests authenticate with an API token in the
	// Authorization header if the token has all of these scopes. If empty,
	// API tokens are not accepted.
	APITokenScopes []string
}

// lastUsedInterval is how often the last used time of a session or API token is updated.
const lastUsedInterval = time.Minute

// Auth is an authentication middleware
func Auth(db *gorm.DB, next http.HandlerFunc, p *AuthParams) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var apiToken *database.APIToken
		user, ok, err := AuthWithSession(db, r)
		if !ok && err == nil && p != nil && len(p.APITokenScopes) > 0 {
			var token database.APIToken
			user, token, ok, err = AuthWithAPIToken(db, r)
			if ok {
				apiToken = &token
			}
			if err != nil {
				DoError(w, "authenticating with API token", err, http.StatusInternalServerError)
				return
			}
			if ok && !token.HasScopes(p.APITokenScopes...) {
				http.Error(w, "This token needs these permissions: "+strings.Join(p.APITokenScopes, ", "), http.StatusForbidden)
				return
			}
		}
		if !ok && err == nil && p != nil && p.AllowGuests {
			next.ServeHTTP(w, r)
			return
		}
		if !ok {
			if p != nil && p.RedirectGuestsToLogin {

				q := url.Values{}
				q.Set("referrer", r.URL.Path)
				path := helpers.GetPath("/login", &q)

				http.Redirect(w, r, path, http.StatusFound)
				return
			}

			RespondUnauthorized(w)
			return
		}
		if err != nil {
			DoError(w, "authenticating with session", err, http.StatusInternalServerError)
			return
		}

		ctx := context.WithUser(r.Context(), &user)
		if apiToken != nil {
			ctx = context.WithAPIToken(ctx, apiToken)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// AuthWithSession performs user authentication with session
func AuthWithSession(db *gorm.DB, r *http.Request) (database.User, bool, error) {
	var user database.User

	sessionKey, err := GetCredential(r)
	if err != nil {
		return user, false, fmt.Errorf("getting credential: %w", err)
	}
	if sessionKey == "" {
		return user, false, nil
	}

	var session database.Session
	err = db.Where("key = ?", sessionKey).First(&session).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, false, nil
	} else if err != nil {
		return user, false, fmt.Errorf("finding session: %w", err)
	}

	if session.ExpiresAt.Before(time.Now()) {
		return user, false, nil
	}

	err = db.Where("id = ?", session.UserID).First(&user).Error

	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, false, nil
	} else if err != nil {
		return user, false, fmt.Errorf("finding user from token: %w", err)
	}

	if now := time.Now(); now.Sub(session.LastUsedAt) > lastUsedInterval {
		if err := db.Model(&session).UpdateColumn("last_used_at", now).Error; err != nil {
			log.ErrorWrap(err, "updating session last used time")
		}
	}

	return user, true, nil
}

// AuthWithAPIToken performs user authentication with an API token in the
// Authorization header.
func AuthWithAPIToken(db *gorm.DB, r *http.Request) (database.User, database.APIToken, bool, error) {
	var user database.User
	var token database.APIToken

	credential, err := getSessionKeyFromAuth(r)
	if err != nil || !strings.HasPrefix(credential, app.APITokenPrefix) {
		return user, token, false, nil
	}

	err = db.Where("hash = ?", app.HashAPIToken(credential)).First(&token).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, token, false, nil
	} else if err != nil {
		return user, token, false, fmt.Errorf("finding API token: %w", err)
	}
	if token.Expired() {
		return user, token, false, nil
	}

	err = db.Where("id = ?", token.UserID).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return user, token, false, nil
	} else if err != nil {
		return user, token, false, fmt.Errorf("finding user from API token: %w", err)
	}

	now := time.Now()
	if token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) > lastUsedInterval {
		if err := db.Model(&token).UpdateColumn("last_used_at", now).Error; err != nil {
			log.ErrorWrap(err, "updating API token last used time")
		}
	}

	return user, token, true, nil
}

func GuestOnly(db *gorm.DB, next http.HandlerFunc) http.HandlerFunc {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, ok, err := AuthWithSession(db, r)
		if err != nil {
			// log the error and continue
			log.ErrorWrap(err, "authenticating with session")
		}

		if ok {
			http.Redirect(w, r, "/", http.StatusFound)
		} else {
			next.ServeHTTP(w, r)
		}
	})
}
