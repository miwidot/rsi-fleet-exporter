package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	webview2 "github.com/jchv/go-webview2"
)

// runGUI öffnet ein WebView2-Fenster mit der RSI-Pledges-Seite. Nach Login sammelt
// ein injizierter Button die Schiffe im echten Browser-Kontext und reicht sie an Go.
func runGUI(out, handle string) {
	os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", "--restore-last-session")

	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "rsi-fleet-exporter")
	if dataDir == "rsi-fleet-exporter" {
		dataDir = "webview2-data"
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:    true, // erlaubt Rechtsklick → DevTools (zum Debuggen)
		DataPath: dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  "RSI Fleet Exporter",
			Width:  1150,
			Height: 820,
			Center: true,
		},
	})
	if w == nil {
		fmt.Fprintln(os.Stderr, "WebView2 konnte nicht starten — WebView2-Runtime installiert?")
		os.Exit(1)
	}
	defer w.Destroy()

	w.Bind("exportFleet", func(shipsJSON string) string {
		var ships []Ship
		if err := json.Unmarshal([]byte(shipsJSON), &ships); err != nil {
			return "Fehler beim Lesen: " + err.Error()
		}
		fleet := Fleet{Handle: handle, Pulled: time.Now().UTC().Format(time.RFC3339), Count: len(ships), Ships: ships}
		data, _ := json.MarshalIndent(fleet, "", "  ")
		abs, _ := filepath.Abs(out)
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return "Schreibfehler: " + err.Error()
		}
		go func() { time.Sleep(3 * time.Second); w.Terminate() }()
		return fmt.Sprintf("%d Schiffe → %s", len(ships), abs)
	})

	// Fortschritt/Fehler in fleet_log.txt (zum Diagnostizieren, falls was hakt).
	w.Bind("logMsg", func(s string) string {
		f, err := os.OpenFile("fleet_log.txt", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err == nil {
			fmt.Fprintln(f, s)
			f.Close()
		}
		return ""
	})

	// Diagnose: rohes HTML der 1. Seite sichern.
	w.Bind("dumpFirstPage", func(html string) string {
		_ = os.WriteFile("pledges_page1.html", []byte(html), 0o644)
		return "ok"
	})

	w.Init(injectJS)
	w.Navigate("https://robertsspaceindustries.com/account/pledges")
	w.Run()
}

// injectJS setzt auf der Pledges-Seite einen Export-Button. Klick holt ALLE Pledges
// in EINER Anfrage (großes pagesize → keine Pagination-Fallen), liest Items mit
// kind=Ship/Vehicle und übergibt sie an Go. Alles wird nach fleet_log.txt geloggt.
const injectJS = `
(function(){
  if (window.__fleetInit) return; window.__fleetInit = true;
  function log(m){ try{ window.logMsg(String(m)); }catch(e){} }
  var SHIPKINDS={'ship':1,'vehicle':1,'ground vehicle':1,'schiff':1,'raumschiff':1,'fahrzeug':1,'bodenfahrzeug':1,'vaisseau':1,'véhicule':1,'nave':1};
  function ready(){
    if(!document.body) return;
    if(location.pathname.indexOf('/account/pledges')<0) return;
    if(document.getElementById('__fleetBtn')) return;
    var btn=document.createElement('button');
    btn.id='__fleetBtn'; btn.textContent='⬇ Fleet → JSON';
    btn.style.cssText='position:fixed;top:14px;right:14px;z-index:2147483647;padding:11px 16px;background:#2ea043;color:#fff;border:0;border-radius:8px;font:600 14px sans-serif;cursor:pointer;box-shadow:0 3px 12px rgba(0,0,0,.45)';
    btn.onclick=async function(){
      btn.disabled=true; btn.textContent='… sammle';
      log('--- Export gestartet '+new Date().toISOString());
      try{
        var byKey={};    // Name|Hersteller → {..., qty} → dedupliziert mit Anzahl
        var lastFirst='';
        for(var p=1;p<=300;p++){   // hoch genug für sehr große Hangars; Abbruch unten am echten Ende
          var url='/account/pledges?page='+p+'&pagesize=100';
          var res=await fetch(url,{credentials:'include'});
          log('Seite '+p+': HTTP '+res.status);
          if(!res.ok) break;
          var html=await res.text();
          if(p===1){ try{ await window.dumpFirstPage(html); }catch(e){} }
          var doc=new DOMParser().parseFromString(html,'text/html');
          var names=doc.querySelectorAll('input.js-pledge-name');
          if(names.length===0) break;                       // keine Pledges mehr → Ende
          var first=(names[0].value||'')+'#'+names.length;
          if(p>1 && first===lastFirst) break;               // RSI gibt dieselbe Seite zurück → Ende
          lastFirst=first;
          doc.querySelectorAll('.item').forEach(function(it){
            var k=it.querySelector('.kind'); if(!k) return;
            var kind=(k.textContent||'').trim();
            if(!SHIPKINDS[kind.toLowerCase()]) return;      // sprachunabhängig (EN/DE/FR/ES)
            var t=it.querySelector('.title'); if(!t) return;
            var name=(t.textContent||'').replace(/\s+/g,' ').trim(); if(!name) return;
            var mfr=''; var l=it.querySelector('.liner');
            if(l){ mfr=(l.textContent||'').replace(/\s+/g,' ').trim().split(' (')[0].trim(); }
            var key=name+'|'+mfr;
            if(byKey[key]) byKey[key].qty++;
            else byKey[key]={name:name, manufacturer:mfr, kind:kind, qty:1};
          });
          log('  Pledges '+names.length+', eindeutige Schiffe bisher '+Object.keys(byKey).length);
          btn.textContent='… Seite '+p+' ('+Object.keys(byKey).length+' Schiffe)';
        }
        var ships=Object.keys(byKey).map(function(kk){ return byKey[kk]; });
        log('Gesammelt: '+ships.length+' eindeutige → speichere…');
        var msg=await window.exportFleet(JSON.stringify(ships));
        log('Export-Ergebnis: '+msg);
        btn.textContent='✔ '+msg; btn.style.background='#238636';
      }catch(e){
        log('FEHLER: '+e+' | '+(e&&e.stack));
        btn.textContent='Fehler (siehe fleet_log.txt)'; btn.disabled=false; btn.style.background='#da3633';
      }
    };
    document.body.appendChild(btn);
  }
  setInterval(ready, 800);
})();
`

// dumpFirstPage-Binding wird in main registriert? Nein — hier, damit gui.go autark ist:
var _ = func() bool { return true }()
