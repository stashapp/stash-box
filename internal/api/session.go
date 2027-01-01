package api

import (
	"errors"
	"net/http"

	"github.com/gorilla/sessions"
	"github.com/stashapp/stash-box/internal/config"
	"github.com/stashapp/stash-box/internal/service"
	"github.com/stashapp/stash-box/internal/service/user"
	"github.com/stashapp/stash-box/pkg/logger"
)

const cookieName = "stashbox"
const usernameFormKey = "username"
const passwordFormKey = "password"
const userIDKey = "userID"
const maxCookieAge = 60 * 60 * 24 * 30 // 1 month

var sessionStore *sessions.CookieStore

func InitializeSession() {
	sessionStore = sessions.NewCookieStore(config.GetSessionStoreKey())
}

// setSessionCookieOptions applies the session cookie attributes before the
// session is saved, so that every Set-Cookie carries them consistently.
func setSessionCookieOptions(session *sessions.Session, maxAge int) {
	opts := session.Options
	opts.MaxAge = maxAge
	opts.HttpOnly = true
	if config.GetIsProduction() {
		opts.Secure = true
	} else {
		opts.Secure = false
		opts.SameSite = http.SameSiteLaxMode
	}
}

func internalServerError(w http.ResponseWriter, r *http.Request, err error) {
	logger.InternalError(logger.WithContext(r.Context()), err, "HTTP request failed")
	http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
}

func handleLogin(fac service.Factory) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		newSession, err := sessionStore.Get(r, cookieName)

		if err != nil {
			internalServerError(w, r, err)
			return
		}

		username := r.FormValue(usernameFormKey)
		password := r.FormValue(passwordFormKey)

		// authenticate the user
		userID, err := fac.User().Authenticate(r.Context(), username, password)

		if errors.Is(err, user.ErrAccessDenied) {
			http.Error(w, user.ErrAccessDenied.Error(), http.StatusUnauthorized)
			return
		} else if err != nil {
			internalServerError(w, r, err)
			return
		}

		newSession.Values[userIDKey] = userID
		setSessionCookieOptions(newSession, maxCookieAge)

		err = newSession.Save(r, w)
		if err != nil {
			internalServerError(w, r, err)
			return
		}
	}
}

func handleLogout(w http.ResponseWriter, r *http.Request) {
	session, err := sessionStore.Get(r, cookieName)
	if err != nil {
		internalServerError(w, r, err)
		return
	}

	delete(session.Values, userIDKey)
	setSessionCookieOptions(session, -1)

	err = session.Save(r, w)
	if err != nil {
		internalServerError(w, r, err)
		return
	}

	// Redirect to home page after successful logout
	http.Redirect(w, r, "/", http.StatusFound)
}

func getSessionUserID(w http.ResponseWriter, r *http.Request) (string, error) {
	session, err := sessionStore.Get(r, cookieName)
	if err != nil {
		setSessionCookieOptions(session, -1)
		if err = session.Save(r, w); err != nil {
			internalServerError(w, r, err)
		}
		return "", nil
	}

	if !session.IsNew {
		userIDInt := session.Values[userIDKey]
		userID, _ := userIDInt.(string)

		// refresh the cookie
		setSessionCookieOptions(session, maxCookieAge)
		err = session.Save(r, w)
		if err != nil {
			return "", err
		}

		return userID, nil
	}

	return "", nil
}
