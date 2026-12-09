package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

// ===== 認証（todo-app と同じ JWT 方式。ユーザーはデータベースの代わりに変数で管理する） =====

// Claims はJWTに入れる情報
type Claims struct {
	UserID int `json:"user_id"`
	jwt.RegisteredClaims
}

type user struct {
	ID           int
	Email        string
	PasswordHash []byte
}

const tokenLifetime = 24 * time.Hour // トークンの有効期限

var (
	jwtSecret  []byte
	users      = map[string]*user{} // メールアドレス → ユーザー
	usersByID  = map[int]*user{}
	nextUserID = 1
	usersMu    sync.Mutex
)

// コンテキストにユーザーIDを入れるときのキー
type ctxKey struct{}

type credentials struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// POST /api/signup : ユーザー登録
// リクエスト例: {"email": "user@example.com", "password": "password123"}
func signup(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形式が正しくありません")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		writeError(w, http.StatusBadRequest, "メールアドレスを正しく入力してください")
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusBadRequest, "パスワードは8文字以上にしてください")
		return
	}
	if len(req.Password) > 72 { // bcrypt で扱える上限
		writeError(w, http.StatusBadRequest, "パスワードは72文字以内にしてください")
		return
	}

	// パスワードはそのまま保存せず、ハッシュ化して保存する
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "サーバーでエラーが発生しました")
		return
	}

	usersMu.Lock()
	defer usersMu.Unlock()
	if _, exists := users[req.Email]; exists {
		writeError(w, http.StatusConflict, "このメールアドレスは既に登録されています")
		return
	}
	u := &user{ID: nextUserID, Email: req.Email, PasswordHash: hash}
	nextUserID++
	users[u.Email] = u
	usersByID[u.ID] = u

	writeJSON(w, http.StatusCreated, map[string]any{"id": u.ID, "email": u.Email})
}

// POST /api/login : ログイン（成功するとJWTを返す）
func login(w http.ResponseWriter, r *http.Request) {
	var req credentials
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形式が正しくありません")
		return
	}
	req.Email = strings.ToLower(strings.TrimSpace(req.Email))

	usersMu.Lock()
	u := users[req.Email]
	usersMu.Unlock()

	// 「メールが無い」と「パスワード違い」を区別しない（登録の有無を推測されないため）
	if u == nil || bcrypt.CompareHashAndPassword(u.PasswordHash, []byte(req.Password)) != nil {
		writeError(w, http.StatusUnauthorized, "メールアドレスまたはパスワードが違います")
		return
	}

	now := time.Now()
	claims := Claims{
		UserID: u.ID,
		RegisteredClaims: jwt.RegisteredClaims{
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(tokenLifetime)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(jwtSecret)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "サーバーでエラーが発生しました")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token, "email": u.Email})
}

// requireAuth は「Authorization: Bearer <トークン>」を確認し、
// 正しければ user_id をリクエストに持たせて次の処理へ進める
func requireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tokenStr, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || tokenStr == "" {
			writeError(w, http.StatusUnauthorized, "ログインが必要です")
			return
		}

		claims := &Claims{}
		_, err := jwt.ParseWithClaims(tokenStr, claims,
			func(t *jwt.Token) (any, error) { return jwtSecret, nil },
			jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), // 想定外の署名方式を拒否
			jwt.WithExpirationRequired(),
		)
		if err != nil || claims.UserID <= 0 {
			writeError(w, http.StatusUnauthorized, "トークンが無効か期限切れです。再度ログインしてください")
			return
		}

		// ユーザーは変数で管理しているため、サーバーを再起動すると消える。
		// そのときは古いトークンを使えないようにする
		usersMu.Lock()
		_, exists := usersByID[claims.UserID]
		usersMu.Unlock()
		if !exists {
			writeError(w, http.StatusUnauthorized, "ユーザーが存在しません。再度ログインしてください")
			return
		}

		ctx := context.WithValue(r.Context(), ctxKey{}, claims.UserID)
		next(w, r.WithContext(ctx))
	}
}
