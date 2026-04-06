package handlers

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"oledger/internal/auth"
	"oledger/internal/db"
	"oledger/internal/format"
	"oledger/internal/models"
	"oledger/internal/stats"
	"oledger/internal/walletxlsx"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

type Server struct {
	DB *sql.DB
}

const (
	setupUsernameMaxRunes = 64
	setupPasswordMinRunes = 8
)

func (s *Server) Register(r *gin.Engine) {
	r.GET("/setup", s.getSetup)
	r.POST("/setup", s.postSetup)
	r.GET("/login", s.getLogin)
	r.POST("/login", s.postLogin)
	r.POST("/logout", s.postLogout)

	authorized := r.Group("/")
	authorized.Use(s.requireAuth)
	authorized.GET("/", s.getHome)
	authorized.POST("/wallets", s.postWallet)
	authorized.POST("/wallets/import", s.postWalletImport)
	authorized.GET("/wallets/:id/export", s.getWalletExport)
	authorized.POST("/wallets/:id/rename", s.postRenameWallet)
	authorized.POST("/wallets/:id/delete", s.postDeleteWallet)
	authorized.GET("/wallets/:id", s.getWallet)
	authorized.POST("/wallets/:id/members/:mid/rename", s.postRenameMember)
	authorized.POST("/wallets/:id/members/:mid/delete", s.postDeleteMember)
	authorized.POST("/wallets/:id/members", s.postMember)
	authorized.POST("/wallets/:id/transactions/:txid/delete", s.postDeleteTransaction)
	authorized.PATCH("/wallets/:id/transactions/:txid", s.patchTransactionJSON)
	authorized.POST("/wallets/:id/transactions/json", s.postTransactionJSON)
	authorized.GET("/wallets/:id/transactions", s.listTransactionsJSON)
	authorized.POST("/wallets/:id/transactions", s.postTransaction)
}

func (s *Server) requireAuth(c *gin.Context) {
	cookie, err := c.Request.Cookie(auth.SessionCookieName())
	if err != nil || !auth.ValidSession(cookie.Value, time.Now()) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Redirect(http.StatusFound, "/login")
			c.Abort()
			return
		}
		c.Status(http.StatusUnauthorized)
		c.Abort()
		return
	}

	ctx := c.Request.Context()
	adminOK, err := db.AdminIsInitialized(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		c.Abort()
		return
	}
	if !adminOK {
		auth.ClearSessionCookie(c.Writer)
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Redirect(http.StatusFound, "/setup")
			c.Abort()
			return
		}
		c.Status(http.StatusUnauthorized)
		c.Abort()
		return
	}

	c.Next()
}

func validSetupUsername(s string) bool {
	if s == "" {
		return false
	}
	if utf8.RuneCountInString(s) > setupUsernameMaxRunes {
		return false
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return false
		}
	}
	return true
}

func (s *Server) getSetup(c *gin.Context) {
	ctx := c.Request.Context()
	ok, err := db.AdminIsInitialized(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if ok {
		c.Redirect(http.StatusFound, "/login")
		return
	}
	c.HTML(http.StatusOK, "setup.html", gin.H{"Title": "Set up"})
}

func (s *Server) postSetup(c *gin.Context) {
	ctx := c.Request.Context()
	ok, err := db.AdminIsInitialized(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if ok {
		c.Redirect(http.StatusFound, "/login")
		return
	}
	renderErr := func(msg string) {
		c.HTML(http.StatusOK, "setup.html", gin.H{"Title": "Set up", "Error": msg})
	}

	user := strings.TrimSpace(c.PostForm("username"))
	pass := c.PostForm("password")
	confirm := c.PostForm("password_confirm")
	if !validSetupUsername(user) {
		renderErr("Enter a username (up to 64 characters, no control characters).")
		return
	}
	if utf8.RuneCountInString(pass) < setupPasswordMinRunes {
		renderErr("Password must be at least 8 characters.")
		return
	}
	if pass != confirm {
		renderErr("Password and confirmation do not match.")
		return
	}
	hash, err := auth.HashPassword(pass)
	if err != nil {
		renderErr("Could not process password. Try a different one.")
		return
	}
	if err := db.CreateInitialAdmin(ctx, s.DB, user, hash); err != nil {
		if errors.Is(err, db.ErrAdminAlreadyInitialized) {
			c.Redirect(http.StatusFound, "/login")
			return
		}
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	auth.ClearSessionCookie(c.Writer)
	c.Redirect(http.StatusFound, "/login")
}

func (s *Server) getLogin(c *gin.Context) {
	ctx := c.Request.Context()
	ok, err := db.AdminIsInitialized(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		auth.ClearSessionCookie(c.Writer)
		c.Redirect(http.StatusFound, "/setup")
		return
	}
	if cookie, err := c.Request.Cookie(auth.SessionCookieName()); err == nil && auth.ValidSession(cookie.Value, time.Now()) {
		c.Redirect(http.StatusFound, "/")
		return
	}
	c.HTML(http.StatusOK, "login.html", gin.H{"Title": "Sign in"})
}

func (s *Server) postLogin(c *gin.Context) {
	ctx := c.Request.Context()
	ok, err := db.AdminIsInitialized(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if !ok {
		c.Redirect(http.StatusFound, "/setup")
		return
	}
	admin, err := db.GetAdmin(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	if admin == nil {
		c.Redirect(http.StatusFound, "/setup")
		return
	}

	user := strings.TrimSpace(c.PostForm("username"))
	pass := c.PostForm("password")
	if user != admin.Username || auth.VerifyPassword(admin.PasswordHash, pass) != nil {
		c.HTML(http.StatusOK, "login.html", gin.H{"Title": "Sign in", "Error": "Invalid username or password"})
		return
	}
	token := auth.SignSession(time.Now())
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     auth.SessionCookieName(),
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int((7 * 24 * time.Hour).Seconds()),
	})
	c.Redirect(http.StatusFound, "/")
}

func (s *Server) postLogout(c *gin.Context) {
	auth.ClearSessionCookie(c.Writer)
	c.Redirect(http.StatusFound, "/login")
}

func (s *Server) getHome(c *gin.Context) {
	ctx := c.Request.Context()
	wallets, err := db.ListWallets(ctx, s.DB)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	errMsg, _ := url.QueryUnescape(c.Query("err"))
	c.HTML(http.StatusOK, "home.html", gin.H{
		"Title":   "Wallets",
		"Wallets": wallets,
		"Err":     errMsg,
	})
}

func (s *Server) postWallet(c *gin.Context) {
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.Redirect(http.StatusFound, "/")
		return
	}
	_, err := db.CreateWallet(c.Request.Context(), s.DB, name)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/")
}

func (s *Server) getWalletExport(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	ctx := c.Request.Context()
	w, err := db.GetWallet(ctx, s.DB, id)
	if err != nil || w == nil {
		c.Status(http.StatusNotFound)
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, id)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	filename := sanitizeLedgerFilenameBase(w.Name) + ".xlsx"
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", contentDispositionAttachment(filename))
	c.Status(http.StatusOK)
	_ = walletxlsx.WriteLedger(c.Writer, txsSortedNewestFirst(txns))
}

func (s *Server) postRenameWallet(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	redirErr := func(msg string) {
		c.Redirect(http.StatusFound, "/?err="+url.QueryEscape(msg))
	}
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		redirErr("Wallet name cannot be empty.")
		return
	}
	ctx := c.Request.Context()
	if w, err := db.GetWallet(ctx, s.DB, id); err != nil || w == nil {
		redirErr("Wallet not found.")
		return
	}
	if err := db.UpdateWalletName(ctx, s.DB, id, name); err != nil {
		if errors.Is(err, db.ErrWalletNotFound) {
			redirErr("Wallet not found.")
			return
		}
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/")
}

func (s *Server) postDeleteWallet(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	ctx := c.Request.Context()
	if w, err := db.GetWallet(ctx, s.DB, id); err != nil || w == nil {
		c.Redirect(http.StatusFound, "/?err="+url.QueryEscape("Wallet not found."))
		return
	}
	if err := db.DeleteWallet(ctx, s.DB, id); err != nil {
		if errors.Is(err, db.ErrWalletNotFound) {
			c.Redirect(http.StatusFound, "/?err="+url.QueryEscape("Wallet not found."))
			return
		}
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/")
}

func (s *Server) postWalletImport(c *gin.Context) {
	redirErr := func(msg string) {
		c.Redirect(http.StatusFound, "/?err="+url.QueryEscape(msg))
	}
	fh, err := c.FormFile("file")
	if err != nil {
		redirErr("Choose an Excel (.xlsx) file to import.")
		return
	}
	walletName, err := walletNameFromImportFile(fh.Filename)
	if err != nil {
		redirErr(err.Error())
		return
	}
	src, err := fh.Open()
	if err != nil {
		redirErr("Could not read the uploaded file.")
		return
	}
	defer src.Close()
	f, err := excelize.OpenReader(src)
	if err != nil {
		redirErr("That file is not a valid Excel workbook.")
		return
	}
	defer func() { _ = f.Close() }()

	rows, err := walletxlsx.ParseAndValidate(f)
	if err != nil {
		redirErr(err.Error())
		return
	}

	ctx := c.Request.Context()
	sqlTx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	defer sqlTx.Rollback()

	wid, err := db.CreateWalletTx(ctx, sqlTx, walletName)
	if err != nil {
		redirErr(err.Error())
		return
	}
	memByName := make(map[string]int64)
	for _, row := range rows {
		if _, ok := memByName[row.Member]; ok {
			continue
		}
		mid, err := db.CreateMemberTx(ctx, sqlTx, wid, row.Member)
		if err != nil {
			redirErr(err.Error())
			return
		}
		memByName[row.Member] = mid
	}
	for _, row := range rows {
		mid := memByName[row.Member]
		if _, err := db.InsertTransactionAt(ctx, sqlTx, wid, mid, row.Type, row.Amount, row.Note, row.When); err != nil {
			redirErr(err.Error())
			return
		}
	}
	if err := sqlTx.Commit(); err != nil {
		redirErr(err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/wallets/"+strconv.FormatInt(wid, 10))
}

func sanitizeLedgerFilenameBase(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch r {
		case '/', '\\', ':', '<', '>', '"', '|', '?', '*':
			b.WriteRune('-')
		default:
			if r < 32 {
				b.WriteRune('-')
			} else {
				b.WriteRune(r)
			}
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "wallet"
	}
	return out
}

func contentDispositionAttachment(filename string) string {
	if filenameIsASCII(filename) {
		esc := strings.ReplaceAll(strings.ReplaceAll(filename, `\`, "-"), `"`, "'")
		return `attachment; filename="` + esc + `"`
	}
	return fmt.Sprintf(`attachment; filename="wallet.xlsx"; filename*=UTF-8''%s`, url.PathEscape(filename))
}

func filenameIsASCII(s string) bool {
	for _, r := range s {
		if r > 127 {
			return false
		}
	}
	return true
}

func walletNameFromImportFile(uploadName string) (string, error) {
	base := filepath.Base(uploadName)
	base = strings.TrimSpace(base)
	if base == "" || base == "." {
		return "", errors.New("missing file name")
	}
	ext := strings.ToLower(filepath.Ext(base))
	if ext != ".xlsx" {
		return "", errors.New("import requires an .xlsx file (same format as export)")
	}
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	if stem == "" {
		return "", errors.New("file name is empty after removing the extension")
	}
	return stem, nil
}

func equityChartPayload(st models.WalletStats) ([]byte, bool) {
	labels := make([]string, 0, len(st.Members))
	values := make([]float64, 0, len(st.Members))
	for _, m := range st.Members {
		if m.Share <= 0 {
			continue
		}
		labels = append(labels, m.Name)
		values = append(values, m.Share)
	}
	if len(values) == 0 || st.TotalWorth <= 0 {
		return nil, false
	}
	b, _ := json.Marshal(gin.H{"labels": labels, "data": values})
	return b, true
}

func custodyChartPayload(st models.WalletStats) ([]byte, bool) {
	labels := make([]string, 0)
	values := make([]float64, 0)
	if st.BalanceInWallet > 1e-9 {
		labels = append(labels, "In wallet")
		values = append(values, st.BalanceInWallet)
	}
	for _, m := range st.Members {
		if m.HeldOutside > 1e-9 {
			labels = append(labels, m.Name+" (held)")
			values = append(values, m.HeldOutside)
		}
	}
	if len(values) == 0 || st.TotalWorth <= 0 {
		return nil, false
	}
	b, _ := json.Marshal(gin.H{"labels": labels, "data": values})
	return b, true
}

const txPerPage = 15

func shortTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Local().Format("2006-01-02 15:04")
}

func txsSortedNewestFirst(txns []models.TransactionRow) []models.TransactionRow {
	out := append([]models.TransactionRow(nil), txns...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out
}

func (s *Server) getWallet(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	ctx := c.Request.Context()
	w, err := db.GetWallet(ctx, s.DB, id)
	if err != nil || w == nil {
		c.Status(http.StatusNotFound)
		return
	}
	members, err := db.ListMembers(ctx, s.DB, id)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, id)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	st := stats.ComputeWalletStats(txns, members)

	// Always render page 1; subsequent pages are fetched via the /transactions JSON endpoint.
	allTx := txsSortedNewestFirst(st.Transactions)
	totalTx := len(allTx)
	totalPages := (totalTx + txPerPage - 1) / txPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	end := txPerPage
	if end > totalTx {
		end = totalTx
	}

	eqJSON, hasEq := equityChartPayload(st)
	custJSON, hasCust := custodyChartPayload(st)
	errMsg, _ := url.QueryUnescape(c.Query("err"))

	c.HTML(http.StatusOK, "wallet.html", gin.H{
		"Title":           w.Name,
		"Wallet":          w,
		"Stats":           st,
		"Members":         members,
		"Transactions":    allTx[:end],
		"TxTotalPages":    totalPages,
		"TxTotalCount":    totalTx,
		"EquityJSON":      template.JS(eqJSON),
		"HasEquityChart":  hasEq,
		"CustodyJSON":     template.JS(custJSON),
		"HasCustodyChart": hasCust,
		"Err":             errMsg,
	})
}

type txListRow struct {
	ID          int64   `json:"id"`
	MemberName  string  `json:"member_name"`
	Type        string  `json:"type"`
	Amount      string  `json:"amount"`
	AmountValue float64 `json:"amount_value"`
	AmountPlain string  `json:"amount_plain"`
	Note        string  `json:"note"`
	When        string  `json:"when"`
}

func (s *Server) listTransactionsJSON(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	ctx := c.Request.Context()
	if w, err := db.GetWallet(ctx, s.DB, walletID); err != nil || w == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, walletID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	all := txsSortedNewestFirst(txns)

	page, _ := strconv.Atoi(c.Query("page"))
	if page < 1 {
		page = 1
	}
	totalPages := (len(all) + txPerPage - 1) / txPerPage
	if totalPages < 1 {
		totalPages = 1
	}
	start := (page - 1) * txPerPage
	if start >= len(all) {
		c.JSON(http.StatusOK, gin.H{"transactions": []txListRow{}, "has_next": false})
		return
	}
	end := start + txPerPage
	if end > len(all) {
		end = len(all)
	}
	slice := all[start:end]

	rows := make([]txListRow, len(slice))
	for i, t := range slice {
		rows[i] = txListRow{
			ID:          t.ID,
			MemberName:  t.MemberName,
			Type:        string(t.Type),
			Amount:      format.Money(t.Amount),
			AmountValue: t.Amount,
			AmountPlain: format.PlainAmountForInput(t.Amount),
			Note:        t.Note,
			When:        shortTime(t.CreatedAt),
		}
	}
	c.JSON(http.StatusOK, gin.H{"transactions": rows, "has_next": page < totalPages})
}

func (s *Server) postMember(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.Redirect(http.StatusFound, "/wallets/"+strconv.FormatInt(walletID, 10))
		return
	}
	_, err = db.CreateMember(c.Request.Context(), s.DB, walletID, name)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, "/wallets/"+strconv.FormatInt(walletID, 10))
}

func (s *Server) postRenameMember(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	memberID, err := strconv.ParseInt(c.Param("mid"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	redir := "/wallets/" + strconv.FormatInt(walletID, 10)
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape("Name cannot be empty"))
		return
	}
	ctx := c.Request.Context()
	if m, err := db.GetMember(ctx, s.DB, walletID, memberID); err != nil || m == nil {
		c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape("Member not found"))
		return
	}
	if err := db.UpdateMemberName(ctx, s.DB, walletID, memberID, name); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, redir)
}

func (s *Server) postDeleteMember(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	memberID, err := strconv.ParseInt(c.Param("mid"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	redir := "/wallets/" + strconv.FormatInt(walletID, 10)
	ctx := c.Request.Context()
	err = db.DeleteMember(ctx, s.DB, walletID, memberID)
	if err != nil {
		if errors.Is(err, db.ErrInvalidLedgerAfterMemberRemoval) {
			msg := "Cannot remove this member: dropping their history would break the pool (for example, others borrowed against their deposits). Remove or change other transactions first."
			c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape(msg))
			return
		}
		if errors.Is(err, db.ErrMemberNotFound) {
			c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape("Member not found"))
			return
		}
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, redir)
}

func parseOptionalAmount(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	return strconv.ParseFloat(s, 64)
}

func (s *Server) postTransaction(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	redir := "/wallets/" + strconv.FormatInt(walletID, 10)
	redirErr := func(msg string) {
		c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape(msg))
	}

	memberID, err := strconv.ParseInt(c.PostForm("member_id"), 10, 64)
	if err != nil {
		c.Redirect(http.StatusFound, redir)
		return
	}
	typ := models.TxType(strings.TrimSpace(c.PostForm("type")))
	switch typ {
	case models.TxDeposit, models.TxBorrow, models.TxReturn, models.TxWithdraw:
	default:
		c.Redirect(http.StatusFound, redir)
		return
	}

	ctx := c.Request.Context()
	m, err := db.GetMember(ctx, s.DB, walletID, memberID)
	if err != nil || m == nil {
		c.Redirect(http.StatusFound, redir)
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, walletID)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	note := strings.TrimSpace(c.PostForm("note"))

	switch typ {
	case models.TxDeposit:
		newAmt, err := parseOptionalAmount(c.PostForm("amount_new"))
		if err != nil {
			redirErr("invalid amount for new capital")
			return
		}
		retAmt, err := parseOptionalAmount(c.PostForm("amount_return"))
		if err != nil {
			redirErr("invalid amount for repayment")
			return
		}
		if err := stats.ValidateDepositSplit(txns, memberID, newAmt, retAmt); err != nil {
			redirErr(err.Error())
			return
		}
		sqlTx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
		defer sqlTx.Rollback()
		if retAmt > 0 {
			if _, err := db.InsertTransaction(ctx, sqlTx, walletID, memberID, models.TxReturn, retAmt, note); err != nil {
				c.String(http.StatusInternalServerError, err.Error())
				return
			}
		}
		if newAmt > 0 {
			if _, err := db.InsertTransaction(ctx, sqlTx, walletID, memberID, models.TxDeposit, newAmt, note); err != nil {
				c.String(http.StatusInternalServerError, err.Error())
				return
			}
		}
		if err := sqlTx.Commit(); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}

	case models.TxReturn:
		amount, err := parseOptionalAmount(c.PostForm("amount"))
		if err != nil || amount <= 0 {
			c.Redirect(http.StatusFound, redir)
			return
		}
		if err := stats.ValidateNext(txns, memberID, models.TxReturn, amount); err != nil {
			redirErr(err.Error())
			return
		}
		if _, err := db.AddTransaction(ctx, s.DB, walletID, memberID, models.TxReturn, amount, note); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}

	default:
		amount, err := parseOptionalAmount(c.PostForm("amount"))
		if err != nil || amount <= 0 {
			c.Redirect(http.StatusFound, redir)
			return
		}
		if err := stats.ValidateNext(txns, memberID, typ, amount); err != nil {
			redirErr(err.Error())
			return
		}
		if _, err := db.AddTransaction(ctx, s.DB, walletID, memberID, typ, amount, note); err != nil {
			c.String(http.StatusInternalServerError, err.Error())
			return
		}
	}

	c.Redirect(http.StatusFound, redir)
}

type patchTxJSONReq struct {
	Amount float64 `json:"amount"`
	Note   string  `json:"note"`
}

func (s *Server) patchTransactionJSON(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	txID, err := strconv.ParseInt(c.Param("txid"), 10, 64)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	var req patchTxJSONReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	ctx := c.Request.Context()
	if w, err := db.GetWallet(ctx, s.DB, walletID); err != nil || w == nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, walletID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	note := strings.TrimSpace(req.Note)
	if _, err := stats.ValidateTransactionEdit(txns, txID, req.Amount, note); err != nil {
		if errors.Is(err, stats.ErrTransactionNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if err := db.UpdateTransaction(ctx, s.DB, walletID, txID, req.Amount, note); err != nil {
		if errors.Is(err, db.ErrTransactionNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

type txJSONReq struct {
	MemberID int64   `json:"member_id"`
	Type     string  `json:"type"`
	Amount   float64 `json:"amount"`
	Note     string  `json:"note"`
}

func (s *Server) postTransactionJSON(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "wallet not found"})
		return
	}
	var req txJSONReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	typ := models.TxType(strings.TrimSpace(req.Type))
	switch typ {
	case models.TxDeposit, models.TxBorrow, models.TxReturn, models.TxWithdraw:
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid transaction type"})
		return
	}
	if req.Amount <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "amount must be positive"})
		return
	}
	ctx := c.Request.Context()
	m, err := db.GetMember(ctx, s.DB, walletID, req.MemberID)
	if err != nil || m == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "member not found"})
		return
	}
	txns, err := db.ListTransactions(ctx, s.DB, walletID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	note := strings.TrimSpace(req.Note)
	if typ == models.TxDeposit {
		if err := stats.ValidateDepositSplit(txns, req.MemberID, req.Amount, 0); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	} else {
		if err := stats.ValidateNext(txns, req.MemberID, typ, req.Amount); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if _, err := db.AddTransaction(ctx, s.DB, walletID, req.MemberID, typ, req.Amount, note); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (s *Server) postDeleteTransaction(c *gin.Context) {
	walletID, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	txID, err := strconv.ParseInt(c.Param("txid"), 10, 64)
	if err != nil {
		c.Status(http.StatusNotFound)
		return
	}
	redir := "/wallets/" + strconv.FormatInt(walletID, 10)
	redirErr := func(msg string) {
		c.Redirect(http.StatusFound, redir+"?err="+url.QueryEscape(msg))
	}

	ctx := c.Request.Context()
	txns, err := db.ListTransactions(ctx, s.DB, walletID)
	if err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	filtered := make([]models.TransactionRow, 0, len(txns))
	found := false
	for _, t := range txns {
		if t.ID == txID {
			found = true
			continue
		}
		filtered = append(filtered, t)
	}
	if !found {
		redirErr("transaction not found")
		return
	}
	if err := stats.ValidateReplayedLedger(filtered); err != nil {
		redirErr(err.Error())
		return
	}
	if err := db.DeleteTransaction(ctx, s.DB, walletID, txID); err != nil {
		c.String(http.StatusInternalServerError, err.Error())
		return
	}
	c.Redirect(http.StatusFound, redir)
}
