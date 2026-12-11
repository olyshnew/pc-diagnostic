package web

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
)

type webAuthConfig struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type webRootConfig struct {
	Web webAuthConfig `json:"web"`
}

func loadAuth() (string, string) {
	raw, err := os.ReadFile("config.json")
	if err != nil {
		return "", ""
	}
	var cfg webRootConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return "", ""
	}
	return cfg.Web.Login, cfg.Web.Password
}

func withBasicAuth(next http.Handler) http.Handler {
	login, password := loadAuth()

	if password == "" {
		fmt.Println("[i] ВНИМАНИЕ: веб-интерфейс работает БЕЗ авторизации.")
		fmt.Println("    Задайте пароль в config.json: \"web\": {\"login\": \"admin\", \"password\": \"...\"}")
		return next
	}

	if login == "" {
		login = "admin"
	}

	fmt.Printf("[✓] Веб-интерфейс защищён Basic Auth (логин: %s)\n", login)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok ||
			subtle.ConstantTimeCompare([]byte(user), []byte(login)) != 1 ||
			subtle.ConstantTimeCompare([]byte(pass), []byte(password)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="PC-Diagnostic"`)
			http.Error(w, "Требуется авторизация", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
