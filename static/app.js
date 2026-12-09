const TOKEN_KEY = "memo-app.token"; // JWT を保存する localStorage のキー
const EMAIL_KEY = "memo-app.email";

const form = document.getElementById("memo-form");
const input = document.getElementById("memo-input");
const list = document.getElementById("memo-list");
const empty = document.getElementById("empty");
const errorEl = document.getElementById("error");
const button = form.querySelector("button");

const userInfo = document.getElementById("user-info");
const userEmail = document.getElementById("user-email");
const logoutButton = document.getElementById("logout-button");
const authForm = document.getElementById("auth-form");
const authEmail = document.getElementById("auth-email");
const authPassword = document.getElementById("auth-password");
const authError = document.getElementById("auth-error");

const aiButton = document.getElementById("ai-button");
const aiError = document.getElementById("ai-error");
const aiLoading = document.getElementById("ai-loading");
const boardArea = document.getElementById("board-area");
const board = document.getElementById("board");

// カテゴリの一覧（ai.go の aiCategories と同じ順番にする）
const CATEGORIES = ["To Do", "予定", "記録", "アイデア", "その他"];
const UNCLASSIFIED = "未分類"; // AIで分類したあとに登録されたメモ

let currentMemos = []; // 最後に取得したメモ一覧（新しい順）

// ===== メモ =====

// メモ一覧を取得して表示する
async function loadMemos() {
  const res = await fetch("/api/memos");
  const memos = await res.json();
  currentMemos = memos;
  renderMemos(memos);
  renderBoard();
}

function renderMemos(memos) {
  list.innerHTML = "";
  empty.hidden = memos.length > 0;

  for (const memo of memos) {
    const li = document.createElement("li");
    li.className = "memo-item";

    const content = document.createElement("p");
    content.className = "memo-content";
    content.textContent = memo.content;

    const date = document.createElement("div");
    date.className = "memo-date";
    date.textContent = new Date(memo.createdAt).toLocaleString("ja-JP");

    li.append(content, date);
    list.append(li);
  }
}

// メモを登録する
form.addEventListener("submit", async (e) => {
  e.preventDefault();
  errorEl.textContent = "";

  const content = input.value.trim();
  if (!content) {
    errorEl.textContent = "メモの内容を入力してください";
    return;
  }

  button.disabled = true;
  try {
    const res = await fetch("/api/memos", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ content }),
    });
    if (!res.ok) {
      const data = await res.json();
      errorEl.textContent = data.error || "登録に失敗しました";
      return;
    }
    input.value = "";
    await loadMemos();
  } catch {
    errorEl.textContent = "通信エラーが発生しました";
  } finally {
    button.disabled = false;
  }
});

// ===== ログイン =====

function getToken() {
  return localStorage.getItem(TOKEN_KEY);
}

function saveLogin(token, email) {
  localStorage.setItem(TOKEN_KEY, token);
  localStorage.setItem(EMAIL_KEY, email);
}

function clearLogin() {
  localStorage.removeItem(TOKEN_KEY);
  localStorage.removeItem(EMAIL_KEY);
}

// ログイン状態に合わせて、表示を切り替える
function updateAuthView() {
  const loggedIn = Boolean(getToken());
  userInfo.hidden = !loggedIn;
  userEmail.textContent = loggedIn ? localStorage.getItem(EMAIL_KEY) : "";
  authForm.hidden = loggedIn;
  aiButton.hidden = !loggedIn;
  if (!loggedIn) {
    aiError.textContent = "";
  }
  renderBoard();
}

// JSON を POST して、エラーなら Error を投げる
async function postJSON(url, body, token, method = "POST") {
  const headers = { "Content-Type": "application/json" };
  if (token) {
    headers.Authorization = `Bearer ${token}`;
  }
  let res;
  try {
    res = await fetch(url, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch {
    // サーバーに届かなかったときだけ「通信エラー」にする
    const err = new Error("通信エラーが発生しました。サーバーが起動しているか確認してください");
    err.status = 0;
    throw err;
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const err = new Error(data.error || "エラーが発生しました");
    err.status = res.status;
    throw err;
  }
  return data;
}

// エラーを画面に出すメッセージに変える（サーバーからの応答が想定外の形だったときなども含む）
function errorMessage(err) {
  if (err.status !== undefined) return err.message;
  console.error(err);
  return "予期しないエラーが発生しました。サーバーを再起動してから、ページを再読み込みしてください";
}

// ログイン / 新規登録（新規登録のあとは、そのままログインする）
authForm.addEventListener("submit", async (e) => {
  e.preventDefault();
  authError.textContent = "";
  const mode = e.submitter?.dataset.mode || "login";
  const credentials = { email: authEmail.value, password: authPassword.value };

  const buttons = authForm.querySelectorAll("button");
  buttons.forEach((b) => (b.disabled = true));
  try {
    if (mode === "signup") {
      await postJSON("/api/signup", credentials);
    }
    const { token, email } = await postJSON("/api/login", credentials);
    saveLogin(token, email);
    authPassword.value = "";
    updateAuthView();
  } catch (err) {
    authError.textContent = errorMessage(err);
  } finally {
    buttons.forEach((b) => (b.disabled = false));
  }
});

logoutButton.addEventListener("click", () => {
  clearLogin();
  updateAuthView();
});

// ===== AIでカテゴリ分け =====

// ログインが切れていたら（401）、ログイン画面に戻す。戻したら true
function handleAuthError(err) {
  if (err.status !== 401) return false;
  clearLogin();
  updateAuthView();
  authError.textContent = err.message;
  return true;
}

aiButton.addEventListener("click", async () => {
  aiError.textContent = "";
  aiButton.disabled = true;
  aiLoading.hidden = false;

  try {
    currentMemos = await postJSON("/api/ai/classify", undefined, getToken());
    renderMemos(currentMemos);
    renderBoard();
  } catch (err) {
    if (!handleAuthError(err)) {
      aiError.textContent = errorMessage(err);
    }
  } finally {
    aiButton.disabled = false;
    aiLoading.hidden = true;
  }
});

// メモのカテゴリを変更して、サーバーに保存する
async function moveMemo(id, category) {
  const memo = currentMemos.find((m) => m.id === id);
  if (!memo || memo.category === category) return;

  // 先に画面を更新してから保存する（失敗したら元に戻す）
  const before = { ...memo };
  Object.assign(memo, { category, categoryReason: "", categoryByUser: true });
  renderBoard();
  aiError.textContent = "";

  try {
    const saved = await postJSON(`/api/memos/${id}/category`, { category }, getToken(), "PUT");
    Object.assign(memo, saved);
  } catch (err) {
    Object.assign(memo, before);
    if (!handleAuthError(err)) {
      aiError.textContent = errorMessage(err);
    }
  }
  renderBoard();
}

// カテゴリごとの列を表示する（ログイン中で、分類済みのメモがあるときだけ）
function renderBoard() {
  const show = Boolean(getToken()) && currentMemos.some((m) => m.category);
  boardArea.hidden = !show;
  board.innerHTML = "";
  if (!show) return;

  const unclassified = currentMemos.filter((m) => !m.category);
  const columns = unclassified.length > 0 ? [UNCLASSIFIED, ...CATEGORIES] : CATEGORIES;

  for (const category of columns) {
    const memos = category === UNCLASSIFIED
      ? unclassified
      : currentMemos.filter((m) => m.category === category);
    board.append(createColumn(category, memos));
  }
}

function createColumn(category, memos) {
  const column = document.createElement("section");
  column.className = "board-column";
  if (category === UNCLASSIFIED) column.classList.add("unclassified");

  const heading = document.createElement("h3");
  heading.textContent = `${category}（${memos.length}）`;
  column.append(heading);

  const cards = document.createElement("div");
  cards.className = "board-cards";
  for (const memo of memos) {
    cards.append(createCard(memo));
  }
  if (memos.length === 0) {
    const hint = document.createElement("p");
    hint.className = "board-empty";
    hint.textContent = "ここにドロップ";
    cards.append(hint);
  }
  column.append(cards);

  // 「未分類」以外の列は、ドロップを受け付ける
  if (category !== UNCLASSIFIED) {
    column.addEventListener("dragover", (e) => {
      e.preventDefault(); // これでドロップできるようになる
      e.dataTransfer.dropEffect = "move";
      column.classList.add("drag-over");
    });
    column.addEventListener("dragleave", (e) => {
      if (!column.contains(e.relatedTarget)) column.classList.remove("drag-over");
    });
    column.addEventListener("drop", (e) => {
      e.preventDefault();
      column.classList.remove("drag-over");
      const id = Number(e.dataTransfer.getData("text/plain"));
      if (id) moveMemo(id, category);
    });
  }
  return column;
}

function createCard(memo) {
  const card = document.createElement("article");
  card.className = "board-card";
  card.draggable = true;
  card.addEventListener("dragstart", (e) => {
    e.dataTransfer.setData("text/plain", String(memo.id));
    e.dataTransfer.effectAllowed = "move";
    card.classList.add("dragging");
  });
  card.addEventListener("dragend", () => card.classList.remove("dragging"));

  const content = document.createElement("p");
  content.className = "board-card-content";
  content.textContent = memo.content;
  card.append(content);

  if (memo.categoryByUser) {
    const badge = document.createElement("span");
    badge.className = "board-badge";
    badge.textContent = "手動で変更";
    card.append(badge);
  } else if (memo.categoryReason) {
    const reason = document.createElement("p");
    reason.className = "board-card-reason";
    reason.textContent = memo.categoryReason;
    card.append(reason);
  }

  // ドラッグできない環境（スマホ・キーボード操作）でも変更できるように、選択欄も付ける
  const select = document.createElement("select");
  select.className = "board-select";
  select.setAttribute("aria-label", "カテゴリを変更");
  if (!memo.category) {
    select.append(new Option("カテゴリを選ぶ", "", true, true));
    select.options[0].disabled = true;
  }
  for (const c of CATEGORIES) {
    select.append(new Option(c, c, false, c === memo.category));
  }
  select.addEventListener("change", () => moveMemo(memo.id, select.value));
  card.append(select);

  return card;
}

updateAuthView();
loadMemos();
