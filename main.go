// rsi-fleet-exporter — liest deine RSI-Pledge-Schiffe (deine eigenen Kontodaten)
// über eine bestehende Browser-Session und speichert sie als JSON.
//
// Es greift NICHT ins Spiel ein (kein AntiCheat-Thema) — es liest nur die
// robertsspaceindustries.com-Hangarseite, so wie es dein Browser auch tut.
//
// Auth: RSI hängt an deinem Login + Cloudflare. Der einfachste Weg für einen
// Prototyp ist, den Cookie + User-Agent aus einer eingeloggten Browser-Session
// zu kopieren (siehe -help / printCookieHelp). Später kann man das durch ein
// eingebettetes WebView2-Login ersetzen.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	pledgesURL = "https://robertsspaceindustries.com/account/pledges"
	defaultUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0.0.0 Safari/537.36"
)

type Ship struct {
	Name         string `json:"name"`
	Manufacturer string `json:"manufacturer,omitempty"`
	Kind         string `json:"kind,omitempty"`
	Qty          int    `json:"qty,omitempty"`
}

type Fleet struct {
	Handle string `json:"handle,omitempty"`
	Pulled string `json:"pulled"`
	Count  int    `json:"count"`
	Ships  []Ship `json:"ships"`
}

func main() {
	cookie := flag.String("cookie", "", "RSI-Cookie-Header (oder @datei.txt). Aus dem Browser-DevTools kopieren.")
	ua := flag.String("ua", defaultUA, "User-Agent — MUSS zum Browser passen, der die Cookies erzeugt hat (wegen Cloudflare).")
	out := flag.String("out", "fleet.json", "Ausgabe-JSON-Datei")
	pageSize := flag.Int("pagesize", 10, "Pledges pro Seite")
	maxPages := flag.Int("max", 50, "Maximale Seitenanzahl (Sicherheitslimit)")
	dump := flag.Bool("dump", false, "Rohes HTML der 1. Seite als pledges_page1.html speichern (zum Selektor-Feintuning)")
	handle := flag.String("handle", "", "RSI-Handle (optional, nur fürs JSON)")
	flag.Parse()

	cookieVal, err := loadCookie(*cookie)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Cookie-Fehler: %v\n\n", err)
		printCookieHelp()
		os.Exit(1)
	}
	if strings.TrimSpace(cookieVal) == "" {
		// Kein Cookie → komfortabler WebView2-Modus: Fenster öffnet RSI, du loggst
		// ein, klickst den Export-Button. (Headless-Cookie-Modus via -cookie bleibt.)
		runGUI(*out, *handle)
		return
	}

	client := &http.Client{Timeout: 30 * time.Second}
	seen := map[string]bool{}
	var ships []Ship

	for page := 1; page <= *maxPages; page++ {
		url := fmt.Sprintf("%s?page=%d&pagesize=%d", pledgesURL, page, *pageSize)
		body, status, err := fetch(client, url, cookieVal, *ua)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Abruf Seite %d fehlgeschlagen: %v\n", page, err)
			break
		}
		if status == 403 || strings.Contains(body, "Just a moment") || strings.Contains(body, "challenge-platform") {
			fmt.Fprintln(os.Stderr, "⚠ Cloudflare/403 — Cookie & User-Agent müssen aus DERSELBEN eingeloggten Browser-Session stammen.")
			break
		}
		if status == 302 || strings.Contains(body, "account/signin") {
			fmt.Fprintln(os.Stderr, "⚠ Nicht eingeloggt (Redirect zum Login) — Cookie ist abgelaufen oder unvollständig.")
			break
		}
		if status != 200 {
			fmt.Fprintf(os.Stderr, "HTTP %d auf Seite %d\n", status, page)
			break
		}
		if *dump && page == 1 {
			_ = os.WriteFile("pledges_page1.html", []byte(body), 0o644)
			fmt.Println("→ pledges_page1.html gespeichert (zum Selektor-Prüfen).")
		}

		found := parsePledges(body)
		if len(found) == 0 {
			break // keine weiteren Seiten
		}
		newCount := 0
		for _, s := range found {
			key := strings.ToLower(s.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			ships = append(ships, s)
			newCount++
		}
		fmt.Printf("Seite %d: %d Einträge (%d neu)\n", page, len(found), newCount)
		if newCount == 0 {
			break
		}
	}

	fleet := Fleet{
		Handle: *handle,
		Pulled: time.Now().UTC().Format(time.RFC3339),
		Count:  len(ships),
		Ships:  ships,
	}
	data, _ := json.MarshalIndent(fleet, "", "  ")
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "Schreiben fehlgeschlagen: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("\n✔ %d Schiffe → %s\n", len(ships), *out)
	if len(ships) == 0 {
		fmt.Println("Keine Schiffe erkannt. Mit -dump starten und die pledges_page1.html teilen → Selektor anpassen.")
	}
}

// fetch holt eine Seite mit Session-Cookie und browser-ähnlichen Headern.
func fetch(c *http.Client, url, cookie, ua string) (string, int, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Cookie", cookie)
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "de,en;q=0.9")
	req.Header.Set("Referer", pledgesURL)
	resp, err := c.Do(req)
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode, err
}

// --- Parsing gegen die echte RSI-Pledges-DOM ---
//
// Jedes Item ist ein Block:
//   <div class="title">Ironclad</div>
//   <div class="kind">Ship</div>
//   <div class="liner">Drake Interplanetary (<span>DRAK</span>)</div>
// Nur Items mit kind=Ship/Vehicle sind echte Schiffe (sauber getrennt von Gear/Paints/Armor).
var reShipItem = regexp.MustCompile(
	`(?is)<div class="title">\s*([^<]+?)\s*</div>\s*<div class="kind">\s*(Ship|Vehicle|Ground Vehicle|Schiff|Raumschiff|Fahrzeug|Bodenfahrzeug|Vaisseau|Véhicule|Nave)\s*</div>(?:\s*<div class="liner">\s*([^(<]+))?`)

func parsePledges(body string) []Ship {
	var out []Ship
	for _, m := range reShipItem.FindAllStringSubmatch(body, -1) {
		name := strings.TrimSpace(html.UnescapeString(m[1]))
		if name == "" {
			continue
		}
		mfr := strings.TrimSpace(html.UnescapeString(m[3]))
		out = append(out, Ship{Name: name, Manufacturer: mfr, Kind: strings.TrimSpace(m[2])})
	}
	return out
}

// --- Cookie-Handling ---

func loadCookie(v string) (string, error) {
	v = strings.TrimSpace(v)
	if strings.HasPrefix(v, "@") {
		b, err := os.ReadFile(strings.TrimPrefix(v, "@"))
		if err != nil {
			return "", err
		}
		return strings.TrimSpace(string(b)), nil
	}
	if v == "" {
		if b, err := os.ReadFile("cookie.txt"); err == nil { // Komfort: cookie.txt daneben
			return strings.TrimSpace(string(b)), nil
		}
	}
	return v, nil
}

func printCookieHelp() {
	fmt.Fprintln(os.Stderr, `So holst du deinen RSI-Cookie (einmalig, ~1 Min):
  1. In Chrome/Edge bei robertsspaceindustries.com einloggen
  2. F12 → Tab "Network" → die Seite /account/pledges neu laden
  3. Auf die "pledges"-Anfrage klicken → Headers → "Request Headers"
  4. Den kompletten Wert von "Cookie:" kopieren
  5. In eine Datei cookie.txt neben die .exe legen (oder -cookie "@cookie.txt")
  Wichtig: Den passenden "User-Agent" aus denselben Request-Headers via -ua setzen,
  sonst blockt Cloudflare (cf_clearance ist an den User-Agent gebunden).

Beispiel:
  rsi-fleet-exporter.exe -cookie "@cookie.txt" -ua "<dein User-Agent>" -handle MiwiDot`)
}
