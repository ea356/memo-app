package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/joho/godotenv"
)

// Memo は1件のメモを表す
type Memo struct {
	ID        int       `json:"id"`
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"createdAt"`
	// カテゴリ（未分類のときは空文字）。AIの分類か、ユーザーの手動変更で決まる
	Category       string `json:"category"`
	CategoryReason string `json:"categoryReason"` // AIがそのカテゴリにした理由（手動変更のときは空）
	CategoryByUser bool   `json:"categoryByUser"` // true なら手動で変更済み（AIで分類し直しても上書きしない）
}

// メモはプログラム内の変数で管理する（サーバー停止で消える）
var (
	memos  []Memo
	nextID = 1
	mu     sync.Mutex
)

func main() {
	// .env から環境変数を読み込む（ファイルが無くてもエラーにしない）
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Fatal(".env の読み込みに失敗しました: ", err)
	}
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		log.Fatal("JWT_SECRET が設定されていません（.env を確認してください）")
	}
	jwtSecret = []byte(secret)

	// Claude API（AI機能）の準備。ANTHROPIC_API_KEY が無くてもメモ帳自体は動く
	setupAI()

	// ログイン不要
	http.HandleFunc("POST /api/signup", signup)
	http.HandleFunc("POST /api/login", login)
	http.HandleFunc("GET /api/memos", listMemos)
	http.HandleFunc("POST /api/memos", createMemo)

	// ログイン必須（requireAuth を通過した場合だけ実行される）
	http.HandleFunc("POST /api/ai/classify", requireAuth(classifyMemos))
	http.HandleFunc("PUT /api/memos/{id}/category", requireAuth(updateMemoCategory))

	// 画面（static フォルダの中だけを配信するので、.env などは外から見えない）
	http.Handle("/", http.FileServer(http.Dir("static")))

	// ポート番号は環境変数 PORT から。未設定なら 8080
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	log.Println("サーバー起動: http://localhost:" + port)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}

// GET /api/memos: メモ一覧を新しい順で返す
func listMemos(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, memosNewestFirst(0))
}

// memosNewestFirst はメモを新しい順に返す（limit が 0 なら全件）
func memosNewestFirst(limit int) []Memo {
	mu.Lock()
	defer mu.Unlock()
	result := make([]Memo, 0, len(memos))
	for i := len(memos) - 1; i >= 0; i-- {
		if limit > 0 && len(result) == limit {
			break
		}
		result = append(result, memos[i])
	}
	return result
}

// POST /api/memos: メモを1件登録する
func createMemo(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形式が正しくありません")
		return
	}
	content := strings.TrimSpace(req.Content)
	if content == "" {
		writeError(w, http.StatusBadRequest, "メモの内容を入力してください")
		return
	}

	mu.Lock()
	memo := Memo{ID: nextID, Content: content, CreatedAt: time.Now()}
	nextID++
	memos = append(memos, memo)
	mu.Unlock()

	writeJSON(w, http.StatusCreated, memo)
}

// PUT /api/memos/{id}/category : メモのカテゴリを手動で変更する（ログイン必須）
// リクエスト例: {"category": "記録"}
func updateMemoCategory(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "メモのIDが正しくありません")
		return
	}
	var req struct {
		Category string `json:"category"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "リクエストの形式が正しくありません")
		return
	}
	if !slices.Contains(aiCategories, req.Category) {
		writeError(w, http.StatusBadRequest, "カテゴリが正しくありません")
		return
	}

	mu.Lock()
	defer mu.Unlock()
	for i := range memos {
		if memos[i].ID == id {
			memos[i].Category = req.Category
			memos[i].CategoryReason = ""
			memos[i].CategoryByUser = true
			writeJSON(w, http.StatusOK, memos[i])
			return
		}
	}
	writeError(w, http.StatusNotFound, "メモが見つかりません")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
