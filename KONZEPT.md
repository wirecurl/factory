# Factory: Sandboxes für Coding-Agenten auf eigenen Linux-Hosts, über offene Schnittstellen gesteuert

Stand: 2026-11-21 · Konzept, erste Ausbaustufen umgesetzt · Arbeitsname „Factory“ (siehe Abschnitt 13)

## 1. Idee

Factory ist die Grundlage, um von anderen Tools aus Sandboxes zu starten, in denen Coding-Agenten (zuerst Claude
Code, dann Codex und weitere) eine Aufgabe umsetzen. Beispiel: In einem Ticket steht ein Umsetzungsplan, ein Klick
startet eine Sandbox, der Agent setzt um, und alles, was dabei passiert, fließt live zurück ins Ticket.

Drei Dinge machen das Projekt aus:

1. **Jede Linux-Maschine kann Host sein.** Ein kleiner Dienst auf der Maschine genügt, Factory legt darin Sandboxes
   an und verwaltet sie.
2. **Alle Schnittstellen, live.** Jede Funktion ist über REST, Event-Strom, Webhooks und MCP erreichbar. Die eigene
   Oberfläche nutzt dieselbe API wie jeder andere Aufrufer.
3. **Abo oder API-Key.** Agenten laufen mit dem Abo des Users (Claude Pro/Max/Team, ChatGPT-Plan) oder mit
   API-Keys.

Factory wird Open Source und soll von anderen selbst betrieben werden können.

## 2. Feste Entscheidungen

1. **Eigenentwicklung.** Kein Aufbau auf T3 Code oder sandbox-agent. Beide dienen als Anschauung.
2. **API zuerst.** Die Oberfläche ist ein Aufrufer unter mehreren und hat keinen eigenen Weg in die Steuerung.
3. **Oberfläche mit zwei Teilen:** Arbeiten (Lauf starten, Chat, Diff, Vorschau) und Betreiben (Hosts, Sandboxes,
   Umgebungen, Zugangsdaten, Aufrufer). Das Betreiben hat eine zentrale Rolle.
4. **Zugangsdaten sind austauschbar:** Abo-Token, API-Key, später Cloud-Anbieter (Bedrock, Vertex). Das Abo ist der
   erste und am besten getestete Fall.
5. **Mit Abo laufen nur die offiziellen CLIs** (`claude`, `codex`) mit dem Login des Users. Keine eigene
   Agent-Schleife.
6. **Jeder Lauf gehört einem Menschen und nutzt nur dessen Zugangsdaten** (neu gefasst 2026-12-14). Ein Lauf hat
   genau eine Person als Besitzer. Er arbeitet mit Zugangsdaten, die dieser Person zustehen: ihrem eigenen Abo, ihrem
   API-Key oder einem API-Key, den ihre Organisation ihr gibt, nie mit dem Abo einer anderen Person. Züge kommen von
   der Person selbst oder von einem Programm mit ihrem Factory-Schlüssel, etwa einer stündlichen Prüfung oder einem
   Ticketsystem. Die Person steht für alles ein, was der Lauf tut: Sie sieht Rückfragen, prüft Ergebnisse und kann
   den Lauf jederzeit anhalten. Die frühere Fassung verlangte, dass die Person jeden Lauf selbst auslöst, und schloss
   Läufe ohne Person mit Abo aus. Das passt nicht zu Läufen, die ein Programm auf Dauer hält (stehende Läufe,
   Abschnitt 4.1). Entscheidend ist, wem der Lauf gehört und wessen Zugang er nutzt, nicht wer den einzelnen Zug
   anstößt. Ob ein Abo für Züge eines Programms genutzt werden darf, regeln die Anbieter (Abschnitt 9).
7. **Nie Zugangsdaten teilen oder rotieren.** Limits werden angezeigt und Läufe in eine Warteschlange gestellt,
   aber nie über fremde Accounts umgangen.
8. **Ein Lauf ist sein Arbeitsstand, nicht sein Container.** Repo-Checkout und Sitzungsstand des Agenten liegen auf
   einem Volume. Die Sandbox bleibt nach einer Antwort warm, damit Folgenachrichten ohne Neustart ankommen und
   laufende Prozesse (Dev-Server, Datenbank, Vorschau) weiterleben. Nach einer Leerlaufzeit (Standard 15 Minuten)
   wird sie abgebaut, und die nächste Nachricht startet eine neue Sandbox auf demselben Arbeitsstand.
9. **Schnittstellen an vier Stellen, je zuerst eine Umsetzung:** Sandbox-Laufzeit (Docker), Agent (Claude Code),
   Git-Anbieter (GitHub), Anmeldung (lokal, später OIDC).
10. **Installation in fünf Minuten:** ein Binary, eine Maschine, keine externe Datenbank.
11. **Code und Doku auf Englisch**, Lizenz Apache-2.0.

## 3. Architektur

```
Aufrufer
 ├─ Factory-Oberfläche ─┐
 ├─ Ticketsystem ───────┼─▶ API ─▶ factory server ◀── factory host (Linux-Maschine 1)
 └─ Projects, andere ───┘    ▲          │                ├─ Sandbox ─ factory runner ─ claude
                             │          │                └─ Sandbox ─ factory runner ─ codex
                             └─ Events ─┘           ◀── factory host (Linux-Maschine 2)
                                (SSE, Webhooks)          └─ Sandbox ─ …

                                Agent ─▶ MCP-Server des Aufrufers (fachliche Rückmeldung)
```

Ein Go-Binary mit drei Rollen:

| Rolle | Läuft wo | Aufgabe |
|---|---|---|
| `factory server` | zentrale Maschine | API, Event-Log, Oberfläche, Zugangsdaten, Warteschlange |
| `factory host` | jede Linux-Maschine | verbindet sich von sich aus zum Server, legt Sandboxes an, überwacht und räumt auf |
| `factory runner` | in jeder Sandbox | startet den Agenten, spricht ACP mit ihm, reicht Events und Eingaben durch |

- Der Host baut die Verbindung zum Server selbst auf. Maschinen hinter NAT brauchen keine offenen Ports.
- Der Runner ist statisch gelinkt und wird in die Sandbox hineingereicht. Jedes Image funktioniert, ohne dass man es
  anpasst.
- Auf einer einzelnen Maschine laufen `server` und `host` in einem Prozess.

### 3.1 Zentrale und Hosts (Stand der Diskussion 2026-11-20)

```
Internet ──443/80──▶ factory server (TLS mit eigenen Let's-Encrypt-Zertifikaten, später Anmeldung)
                    │
              factory server ── Egress-Proxy (Allowlist, setzt echte Tokens ein)
               ▲    ▲
   je Host eine ausgehende Verbindung (TLS mit Zertifikat auf beiden Seiten, Port 443)
               │    │
          host A   host B ── Sandboxes ── runner ── Agenten (Arbeit, Advisor, …)
```

**Verbindung.** Jeder Host baut von sich aus eine dauerhafte Verbindung zur Zentrale auf: TLS 1.3, beide Seiten
mit Zertifikat. Darüber laufen Steuerung, Events, Dateien und Diff als getrennte Ströme; die Vorschau bekommt eigene
Verbindungen, damit ein großer Download den Chat nicht bremst. Hosts brauchen keinen offenen Port und keine
öffentliche IP. Eine VPN (Headscale, NetBird, WireGuard) wurde geprüft: Factory braucht nur die Sternform Host ↔
Zentrale, dafür wäre sie ein zusätzlicher Dienst auf jeder Maschine. Für Admin-Zugang per SSH auf Hosts ohne
öffentliche IP kann Headscale später daneben stehen.

**Beitritt und Sperren.** In der Oberfläche „Host hinzufügen“: Factory zeigt einen Befehl mit Einmal-Token. Der
Host erzeugt seinen Schlüssel selbst (er verlässt die Maschine nie), die Zentrale signiert das Zertifikat. Sperren
wirkt sofort: Die Zentrale prüft bei jeder Verbindung gegen ihre Liste und trennt bestehende.

**Was wo liegt:**

| Wo | Was |
|---|---|
| Zentrale | Läufe, maßgebliches Event-Log, Bilder, User, Zugangsdaten (verschlüsselt), Hosts und Zertifikate, Agentenprofile, Einstellungen, Warteschlange, Zuordnung Lauf → Host, Katalog der Agenten und Modelle |
| Host | Volumes mit dem Arbeitsstand, Container, Image-Cache, Zwischenspeicher für Events bis zur Bestätigung, Runner-Logs |
| hoch zur Zentrale | Events (fortlaufend nummeriert, bestätigt), Zustand des Hosts |
| runter zum Host | Befehle, Bilder mit dem Prompt, Platzhalter statt Zugangsdaten |
| auf Abruf | Dateien, Diff, Vorschau: von der Zentrale über den Host in die Sandbox |

Ein Lauf ist an seinen Host gebunden, weil die Volumes dort liegen. Fällt der Host aus, ist der Arbeitsstand weg,
bis es eine Sicherung gibt (Branch pushen oder Snapshot).

**Ausgang.** Sandboxes und Hosts erreichen das Internet nur über den Egress-Proxy der Zentrale; die Firewall des
Hosts sperrt alles andere.

**Vorschau.** Die Zentrale nimmt alle Vorschau-Adressen selbst an (kein Caddy davor) und leitet über den Host in die
Sandbox weiter. Die Vorschau bekommt eine eigene registrierbare Domain (nicht nur eine Subdomain der Oberfläche),
damit Apps in der Vorschau keine Cookies der Oberfläche setzen können. Wildcard-Zertifikat per DNS-Challenge, damit
die Adressen der Läufe nicht in den öffentlichen Zertifikatslogs stehen.

**Domains und HTTPS (steht, 2026-11-20).** Alles in Einstellungen → Domains and HTTPS: Domain der Oberfläche
(Zertifikat per HTTP-/TLS-Challenge, kein Token nötig), Vorschau-Domain mit DNS-Anbieter (Hetzner Cloud API,
Cloudflare; Token verschlüsselt im Tresor, vor dem Speichern geprüft, nie bei Agenten), optional E-Mail, Test-
Zertifikate von Let's-Encrypt-Staging. Die Seite zeigt Zertifikate (Zustand, Aussteller, Ablauf, Erneuerung,
Fehler), Ports 443/80 und eine DNS-Prüfung gegen öffentliche Resolver. Solange es keine Anmeldung gibt, zeigt die
Domain der Oberfläche nur die Doku und einen Hinweis; die API antwortet dort 403.

## 4. Sandbox

Basis ist die Docker-API mit wählbarer Laufzeit. Dieselbe Schnittstelle trägt drei Isolationsstufen:

| Stufe | Laufzeit | Voraussetzung |
|---|---|---|
| Grundschutz | Docker mit `runc` | läuft überall |
| stärker | gVisor (`runsc`), Standard wo verfügbar | fast überall installierbar |
| VM-Grenze | Kata Containers (microVM) | KVM auf dem Host |

Der Host-Dienst erkennt, was die Maschine kann. Die Oberfläche zeigt die Stufe jeder Sandbox.

Pro Sandbox:
- eigene UID, CPU- und RAM-Limit
- kein Docker-Socket, keine Host-Dateien
- eigenes Netz, ausgehender Verkehr nur über einen Proxy mit Allowlist (Anbieter, Git, Paket-Registries); die
  MCP-Server des Laufs erreicht der Agent über das Gateway, ohne Eintrag in der Allowlist (Abschnitt 6)
- ein Volume für den Arbeitsstand (Repo und Sitzungsstand des Agenten)

### 4.1 Aufräumen

Grundsatz: Die Lauf-Akten auf dem Host sind der Soll-Zustand, Docker ist der Ist-Zustand. Das Aufräumen gleicht
beides ab und erklärt jede Aktion mit einem Grund. Es fasst nur an, was Factorys Kennzeichnung trägt
(`factory.managed`), fremde Container und Volumes auf derselben Maschine bleiben unberührt.

| Was | Lebensdauer | Wird entfernt, wenn |
|---|---|---|
| Container (Sandbox) | beliebig viele Züge eines Laufs, bis zur Leerlaufzeit (Standard 15 Minuten nach der letzten Antwort) | die Leerlaufzeit abläuft; jemand sie stoppt; ein Zug seine Höchstlaufzeit überschreitet; die Höchstlebensdauer (Standard 12 Stunden) erreicht ist; es keine Lauf-Akte dazu gibt; sie nicht die aktuelle Sandbox ihres Laufs ist |
| Volumes (Arbeitsstand) | der Lauf plus Aufbewahrungsfrist (Standard 7 Tage nach dem letzten Zug) | die Frist abgelaufen ist; es keine Lauf-Akte dazu gibt; der Plattenplatz knapp wird (älteste ruhende Läufe zuerst) |
| Event-Log und Lauf-Akte | länger als der Arbeitsstand | eigene, längere Frist (noch nicht umgesetzt); beim stehenden Lauf fallen Züge älter als 30 Tage aus dem Event-Log |
| Images der Umgebungen | bis sie ersetzt sind | ältere Fassungen einer Umgebung, die kein Lauf auf dem Host mehr nutzt |
| Zugangsdaten in der Sandbox | so lange wie die Sandbox | mit dem Container |

Regeln:
- **Schonfrist:** Objekte, die jünger als zwei Minuten sind, gelten nie als verwaist. So kann das Aufräumen nicht
  mit einem Lauf kollidieren, der gerade angelegt wird. Die Höchstlaufzeit gilt ohne Schonfrist.
- **Die Höchstlebensdauer steht am Container selbst.** Der Host setzt sie auch dann durch, wenn der Server nicht
  erreichbar ist oder der Host-Dienst neu gestartet wurde.
- **Absturz ist ein Zustand, kein Datenverlust.** Verschwindet eine Sandbox mitten im Zug, wird der Lauf als
  „unterbrochen“ markiert. Arbeitsstand und Sitzung bleiben, der Lauf lässt sich fortsetzen.
- **Abgelaufen heißt: Arbeitsstand weg, Verlauf bleibt.** Ein abgelaufener Lauf lässt sich nicht fortsetzen, sein
  Event-Log ist weiter lesbar, und der Grund steht in der Akte.
- **Stehende Läufe** (Stand 2026-12-14): Ein Lauf, den ein Programm auf Dauer hält, etwa mit einer Nachricht
  pro Stunde, wird auf Wunsch seines Besitzers oder eines Admins „stehend“. Sein Arbeitsstand läuft nie ab und
  fällt auch bei knappem Plattenplatz nicht weg; nur wer ihn ausdrücklich löscht, entfernt ihn. Die
  Höchstlebensdauer beendet seine Sandbox nie mitten im Zug, sondern ersetzt sie nach dem Zug. Damit sein
  Event-Log nicht ohne Ende wächst, behält er die Ereignisse der letzten 30 Tage (einstellbar) und verliert ältere
  Züge ganz. Das Umschalten ist ein Ereignis mit dem Namen dessen, der umgeschaltet hat.
- **Probelauf:** Jede Aufräumrunde lässt sich ohne Wirkung ausführen und zeigt, was sie täte.
- **Auslöser:** am Ende jedes Zugs, regelmäßig im Host-Dienst, beim Start des Host-Dienstes und bei knappem
  Plattenplatz. In der ersten Ausbaustufe ist es der Befehl `factory gc`.

### 4.2 Lebensdauer einstellen und von Hand steuern

Fünf Werte gelten für den ganzen Host und lassen sich im laufenden Betrieb ändern, über die API oder die
Einstellungen in der Oberfläche:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Leerlaufzeit | 15 Minuten | wie lange eine Sandbox nach einer Antwort wach bleibt; `0s` legt sie sofort schlafen, `never` lässt sie wach, bis jemand sie stoppt |
| Höchstlebensdauer | 12 Stunden | harte Grenze für eine Sandbox; die eines stehenden Laufs endet erst nach dem Zug |
| Höchstlaufzeit eines Zugs | 2 Stunden | harte Grenze für einen Auftrag |
| Aufbewahrung | 7 Tage | wie lange der Arbeitsstand nach dem letzten Zug bleibt; gilt für neue Läufe |
| Verlauf stehender Läufe | 30 Tage | wie weit ein stehender Lauf sein Event-Log zurück behält; mindestens ein Tag |

Jeder Lauf kann Leerlaufzeit und Aufbewahrung für sich überschreiben, beim Start oder später. Ein Ticketsystem
startet einen Lauf zum Beispiel mit Leerlaufzeit `0s`: Die Sandbox geht nach der Bearbeitung sofort schlafen, der
Arbeitsstand bleibt für Rückfragen und Nacharbeit.

„Schlafen“ heißt: Der Container ist weg, Dateien und Sitzung bleiben auf den Volumes. Prozesse in der Sandbox
überleben das nicht. Ein echtes Einfrieren mit laufenden Prozessen gibt es noch nicht.

Jede Sandbox lässt sich von Hand steuern: wecken (Sandbox starten, ohne Auftrag), schlafen legen, und den Lauf
löschen (Arbeitsstand sofort entfernen, Event-Log bleibt).

**Server nach dem Schlafen (steht, 2026-11-21).** Ein Lauf merkt sich pro veröffentlichtem Port, wie der Server
gestartet wurde: Der Runner findet den Prozess hinter dem lauschenden Socket und den Befehl darüber (unter der
Tool-Shell des Agenten, oder den obersten Prozess bei einem im Hintergrund gestarteten Server). Menschen können den
Befehl ändern oder ergänzen; ihr Eintrag wird nie von der Erkennung überschrieben. „Wecken und Server starten“
führt die Befehle in der geweckten Sandbox aus, ohne Agent und ohne Abo-Verbrauch.

Das Öffnen der Vorschau weckt einen schlafenden Lauf und startet seine Server; ist die Sandbox wach und lauscht auf
dem Port nichts, startet es die Server (seit 2026-12-02 standardmäßig, vorher eine Host-Einstellung, standardmäßig
aus). Ein Lauf kann das abschalten. Weil jeder mit der Adresse das auslösen kann, höchstens einmal pro Minute und
Lauf; Besucher sehen eine Seite, die sich neu lädt, bis der Server antwortet. Ist es abgeschaltet, führt die Seite
„schläft“ angemeldete Menschen über die Domain der Oberfläche zum Wecken.

Vor dem Löschen eines Arbeitsstands sichert der Host, was davon nicht auf GitHub ist (nicht gepushte Commits und
nicht committete Änderungen), im Verzeichnis des Laufs und vermerkt es im Event-Log. Gelingt das nicht, bleibt der
Arbeitsstand bis zu einem Tag länger und das Sichern wird erneut versucht (steht seit 2026-11-21).

**Umgebungen pro Repo** (steht seit 2026-12-02): Ein Admin legt für ein Repo Debian-Pakete und ein Setup-Skript
fest. Der Server baut daraus ein eigenes Image auf dem Sandbox-Image, mit den Versionen, die `mise.toml`, `.nvmrc`
oder `.python-version` des Repos festlegen, systemweit installiert. Neue Läufe des Repos starten davon, sobald ein
Host es hat; Hosts laden es über ihre Verbindung wie das Sandbox-Image. `devcontainer.json` wird nicht gelesen.

**Dienste wie eine Datenbank** (steht seit 2026-11-30): Auf Hosts mit der Laufzeit `runsc-docker` (gVisor mit
Raw-Sockets) hat jede Sandbox ein eigenes Docker. Der Runner startet bei jedem Start der Sandbox die Dienste aus der
Compose-Datei des Repos, die aus Images laufen; was aus dem Repo gebaut wird, ist die Anwendung und bleibt dem
Agenten. Die Ports liegen auf dem localhost der Sandbox, die Einstellungen des Projekts passen also unverändert.
Images und Daten liegen auf einem dritten Volume des Laufs und überstehen den Schlaf. Root und alle Capabilities
gelten nur gegenüber dem Kernel von gVisor; damit eine Sandbox mit Raw-Sockets nicht im Namen einer anderen senden
kann, bindet der Host ihren Port an der Bridge per nftables an ihre eigene MAC- und IPv4-Adresse. Pulls gehen über
den Egress; Ziele außerhalb der Allowlist erfragt der Lauf im Gespräch.

**Die App eines Repos: `factory.yml`** (steht seit 2026-12-02). Ein Lauf braucht die App oft selbst, etwa
für Screenshots zu einem Todo, und jeder Lauf beginnt mit einem frischen Klon und einer leeren Datenbank. Wie die App
eingerichtet und gestartet wird, steht deshalb im Repo, versioniert mit dem Code, in einer `factory.yml` im
Wurzelverzeichnis:

```yaml
app:
  setup: mise run setup     # vor jedem Start; darf mehrfach laufen und fragt nichts
  start:                    # laufen im Hintergrund; die Ports erkennt Factory
    - mise run dev:api
    - mise run dev:web
```

Die Befehle verweisen am besten auf die Einstiegspunkte, die das Projekt ohnehin hat (mise-Task, Makefile-Target,
npm-Script, `bin/setup`), damit sie auch Entwicklern helfen und mit dem Code gepflegt werden; ändert sich etwa das
Anlegen eines Test-Users, ändert es derselbe Commit. Factory selbst weiß nichts über Frameworks: Es führt nach den
Compose-Diensten `setup` aus und startet dann jeden `start`-Befehl, jeweils mit Log; die Ports findet die bekannte
Erkennung. So funktioniert es für jede Art von Projekt, das Verstehen des Projekts bleibt beim Agenten.

- **Wann die App startet:** nicht von selbst. Über „App starten“ in der Vorschau, beim Aufruf einer Vorschau-Adresse
  (schläft der Lauf, wird er geweckt; ist er wach und auf dem Port lauscht nichts, startet die App), oder bei jedem
  Start der Sandbox, wenn der Lauf so gestartet wurde (`app: true`, etwa von einem Ticketsystem für Todo-Läufe). Den
  Start über die Adresse kann ein Lauf abschalten; höchstens einmal pro Minute.
- **Ohne `factory.yml`** startet Factory die Befehle, die der Lauf pro Port kennt (vom Agenten gestartet, oder von
  einem Menschen eingetragen); kennt er keine, meldet der Lauf das, und der Agent kann die App einrichten.
- **Der Agent** erfährt in seinen Anweisungen, dass es die Datei gibt, wo die Logs liegen, und dass er die App nicht
  ein zweites Mal startet. Scheitert `setup`, liest er das Log und repariert es im selben Branch.
- **Fehlt die Datei** und kennt der Lauf keine Server, fragt er im Gespräch (wie bei Netzzielen außerhalb der
  Allowlist): „In einem eigenen Lauf einrichten“ (empfohlen), „Nur in diesem Lauf starten“, „Für dieses Repo nicht mehr
  fragen“ (rückgängig zu machen; der Server merkt es sich pro Repo). Einrichten startet einen eigenen Lauf auf
  demselben Basis-Branch mit festem Auftrag: das Projekt untersuchen, Einstiegspunkte im Werkzeug des Projekts
  anlegen, ein Setup schreiben, das mehrfach laufen kann und nichts fragt (Abhängigkeiten, Migrationen, Test-User,
  Seed-Daten), bei Entscheidungen per Formular nachfragen, von frischem Zustand aus prüfen (mit Screenshot), den Login
  in `AGENTS.md` notieren. Endet ein Zug dieses Laufs mit Commits, öffnet Factory den PR selbst.
- **Paket-Caches pro Repo und Host:** Die Läufe eines Repos teilen sich ein Volume `factory-cache-<repo>` unter
  `/cache`; der Runner leitet uv, pip, Poetry, npm, pnpm, Yarn, Bun, Composer, Bundler, Go, Deno und mise dorthin, wenn
  Image oder Host nichts anderes setzen. Läufe desselben Repos sehen, was andere dort ablegen, fremde Repos nicht; das
  Volume geht, wenn auf dem Host kein Lauf des Repos mehr übrig ist.

### 4.3 Speicher und viele Läufe (Konzept, 2026-12-03)

Anlass: Ein Lauf mit Postgres, Mailpit, Web-Devserver und Backend brauchte mehr als die 2 GB seiner Sandbox, der
Kernel beendete sie (Exit 137). Ein offener Vorschau-Tab weckte sie danach jede Minute wieder, und die Oberfläche
zeigte das als gewöhnliches Schlafen. Unter gVisor zählt alles in der Sandbox in einem Block gegen das Limit: Agent,
App, Compose-Dienste, Dateicache, tmpfs.

Grundsatz: **Viele Läufe heißt Durchsatz, nicht Gleichzeitigkeit.** Ein schlafender Lauf kostet keinen Speicher,
ein arbeitender ohne App wenig, ein Lauf mit App viel. Factory verteilt den Speicher, statt Sandboxen sterben zu
lassen, und sagt überall (Oberfläche, Events, API, MCP), was passiert und warum.

1. **Ehrliche Meldungen (steht, 2026-12-03).** Der Host liest den Speicher jeder Sandbox aus ihrer cgroup.
   `sandbox.memory` warnt ab 90 % des Limits, ein Ende ohne Auftrag hat eine Ursache (`memory`, `killed`,
   `exited`) in `sandbox.stopped` und am Lauf (`crash`). Die Oberfläche zeigt das als Fehler, nicht als Schlafen.
2. **Vorschau startet nur auf Knopfdruck (steht, 2026-12-03).** Das Öffnen der Adresse bietet den Start an; Link-
   Vorschauen, Crawler und offene Tabs starten nichts. Nach einem Absturz weckt ein Besuch gar nicht mehr, und nach
   Speichermangel startet die nächste Sandbox die App nicht von selbst.
3. **zram (steht, 2026-12-03):** Der Installer richtet komprimierten Swap im Speicher ein, wenn die Maschine keinen
   Swap hat. Eine kurze Spitze macht die Sandbox langsam statt tot.
4. **App nach Bedarf.** Start und Stopp per Knopf (Stopp steht seit 2026-12-03: beendet die Server der App, auch
   die vom Agenten gestarteten, und hält die Compose-Dienste an; Sandbox und Agent laufen weiter). Die Vorschau in
   Factory startet nie von selbst, die externe Adresse nur auf Knopfdruck. Der Agent fordert die App mit
   `factory app start` an (steht, 2026-12-03): Der Runner fragt über einen Socket in der Sandbox beim Host an, der
   startet sie wie für jeden anderen, und der Befehl wartet, bis sie lauscht, und nennt die Ports; läuft sie schon,
   sagt er das. Seine Anweisungen verbieten zweite Kopien. Was der Agent für seinen Zug startet (die App per Befehl
   und Server, die er selbst im Hintergrund startet), stoppt fünf Minuten nach dem Zug, wenn seither niemand die
   Vorschau geöffnet hat und keine Verbindung zu ihr offen ist; die Compose-Dienste bleiben, weil Tests sie
   brauchen. Eine App, die ein Mensch oder Besucher gestartet hat, bleibt. Offen: Apps stoppen, die ein Mensch
   gestartet und eine Weile nicht mehr angesehen hat.
5. **Eine Warteschlange über alle Hosts, auf der Zentrale (steht, 2026-12-03).** Hosts melden ihr Speicherbudget
   (RAM minus Reserve, `--memory-reserve`, Standard ein Achtel, mindestens 768 MB) und den gemessenen Verbrauch
   jeder Sandbox (`GET /v1/memory`); die Zentrale prüft vor jedem Sandbox-Start, ob Platz ist. Eine Sandbox zählt
   mit dem Größeren aus Verbrauch und Schätzwert ihres Repos, mit und ohne App getrennt gelernt aus den Spitzen der
   letzten fünf Sandboxen (`sandbox.stopped` trägt sie), anfangs 1,5 GB mit App und 640 MB ohne. Neue Läufe gehen
   auf den Host mit dem meisten Platz. Reicht es nicht: untätige Sandboxen schlafen legen (für eine Nachricht nach
   einer Minute ohne Nutzung, für einen neuen Lauf nach drei, für Besucher nach zehn; arbeitende nie), sonst
   einreihen. Eine Warteschlange für alle Hosts, auf Platte: Nachrichten an Läufe vor neuen Läufen, je in
   Reihenfolge; was auf einem Host nicht passt, lässt Spätere dort nicht vorbei. Der Lauf trägt `queue` (Position,
   Grund, erwarteter Bedarf; nach Fehlschlag `error`), ein wartender neuer Lauf den Zustand `queued`. Wecken,
   Rückfragen, Commits und Besucher warten nicht, sie bekommen `host_full` mit `retryAfter`. Oberfläche: Hinweis
   über dem Eingabefeld mit Position, Grund und „zurücknehmen“; Maschinen zeigen, was die Sandboxen vom Budget
   nutzen. Offen: warme Caches bei der Wahl des Hosts bevorzugen; eine eigene Seite für Besucher, wenn kein Platz
   ist; schlafen gelegte Sandboxen komprimieren den Kontext nicht vorher (Prompt-Cache).
6. **Umzug als Werkzeug der Warteschlange.** Bestehende Läufe hängen an ihrem Host, weil ihre Volumes dort liegen.
   Ist der voll und ein anderer frei, zieht die Zentrale einen schlafenden Lauf um (Volumes über die
   Host-Verbindung kopieren), statt ihn warten zu lassen; ebenso, wenn ein Host geräumt wird. Das gilt auch für
   Läufe, die es heute schon gibt.

## 5. Agent-Anbindung

Zwischen Runner und Agent gilt ein Protokoll: das **Agent Client Protocol (ACP)**. Es definiert Nachrichten,
Tool-Aufrufe, Diffs, Pläne, Rückfragen und Freigaben. Es gibt Adapter für Claude Code und Codex, weitere ACP-Agenten
laufen ohne Zusatzarbeit.

- Der Claude-Adapter (`@agentclientprotocol/claude-agent-acp`) baut auf dem Claude Agent SDK auf, derselben Basis,
  die T3 Code für Claude nutzt. Im Spike lief er mit Abo-Token und lieferte alle nötigen Events: Text gestreamt,
  Tool-Aufrufe mit Status, Dateiänderungen als Diff, Sitzungstitel, Kontextverbrauch und den Stand der Abo-Limits.
- Risiko: Anthropic erlaubt Dritten Abo-Login in Produkten auf Basis des Agent SDK nur mit Freigabe (Abschnitt 9).
  Für den Selbstbetrieb mit eigenem Abo ist das dieselbe Lage wie bei T3 Code und Zed, gesichert ist sie nicht.
- Ausweg hinter derselben internen Schnittstelle: die CLIs direkt ansprechen (`claude -p` mit stream-json in beide
  Richtungen, `codex app-server`).
- Aufrufer programmieren nie gegen ACP, sondern gegen das Event-Schema von Factory (Abschnitt 7).
- Codex läuft über den ACP-Adapter von Zed (`@zed-industries/codex-acp`).

### 5.1 Rollen und Advisor

Ein Lauf kann mehrere Agenten-Sitzungen in derselben Sandbox haben, jede mit eigener Rolle, eigenem Agenten, Modell
und Zugangsdaten. Die erste zusätzliche Rolle ist der **Advisor**, nach dem Vorbild von oh-my-pi:

- eine eigene Sitzung, z. B. Codex mit GPT und ChatGPT-Abo, während Claude Code mit Opus und Claude-Abo arbeitet
- bekommt nach jedem Zug (einstellbar: am Ende, jeden n-ten Zug) den neuen Ausschnitt des Verlaufs aus dem
  Event-Log als Text: Nachrichten, Denkschritte, Werkzeugaufrufe, Diffs. Dadurch ist der Anbieter egal.
- darf nur lesen; der Runner lehnt seine Freigaben zum Ändern ab
- antwortet mit Hinweisen und einer Schwere: `nit` wird gesammelt und beim nächsten Zug mitgegeben, `concern` und
  `blocker` gehen über das Steering in die laufende Arbeit
- Regeln gegen Lärm: keine Wiederholung, wenige Hinweise pro Durchgang, Pause nach einer Unterbrechung, weckt den
  Agenten nicht wieder auf, wenn ein Mensch ihn gestoppt hat
- jeder Hinweis erscheint als eigene Karte im Chat, mit Modell und Kosten

**Fragen an der Zeile** (steht seit 2026-12-02): Neben Worker und Advisor kann ein Mensch zu markierten Codezeilen
eine Frage stellen. Eine dritte, nur lesende Sitzung (Agent und Modell des Workers, Werkzeuge wie beim Advisor)
antwortet nebenher, eine Sitzung je Strang, solange die Sandbox wach ist; der Worker wird nicht unterbrochen und
erfährt nichts davon, bis der Mensch den Strang als Notiz an die nächste Nachricht hängt.

Ob der Advisor bei neuen Läufen dabei ist, ist einstellbar; jeder Lauf kann ihn beim Start und später an- oder
abschalten und das Profil wählen. Eingestellt wird alles in **Agentenprofilen** in der Oberfläche: je Rolle Agent, Modell, Denkaufwand, Freigabemodus,
Zugangsdaten; beim Advisor zusätzlich Takt und Strenge.

**Was eine Rolle kann, darf und soll** (Stand 2026-11-20): jede Rolle hat einen Grundtext, den alle ihre Agenten
bekommen (für den Advisor liefert Factory einen mit); jedes Profil ergänzt eigene Anweisungen, Skills, Helfer
(Subagenten mit eigenem Modell und eigenen Werkzeugen) und Rechte (erlaubte und verbotene Werkzeugregeln). Alles
wird in der Oberfläche gepflegt. In der Sandbox landet es schreibgeschützt dort, wo Claude Code verwaltete
Einstellungen liest, so dass der Agent es nicht ändern kann und es Vorrang vor Repo-Dateien hat. Vorbild war der
Aufbau bei oh-my-pi (Rollen-Prompt, Werkzeugliste, Ergebnisformat), die Texte sind eigene.

Eine neue Installation bringt einen Startsatz mit: Profile für Bauen (Standard), UI/UX, Planen, Debuggen, Review,
Sicherheit, Betrieb, Doku und den Advisor, dazu 13 Skills und 5 Helfer, ausgerichtet am Stand Ende 2026 (Agent-Skills-
Standard, kurze Regeln mit festem Ergebnis). Was hier niemand geändert hat, folgt neuen Fassungen aus Factory-Updates.

oh-my-pi selbst wurde geprüft und nicht übernommen: Es nutzt das Claude-Abo, indem es sich gegenüber Anthropic als
Claude Code ausgibt (Entscheidung 5), und bringt sonst wenig, was Claude Code nicht hat.

### 5.2 Kontext-Management (Konzept, 2026-11-21)

**Grundsatz: Factory besitzt den Arbeitsstand, der Kontext eines Agenten ist austauschbar.** Was ein Lauf weiß,
liegt bei Factory: Aufgabe, Plan, Entscheidungen, Diff und Commits, offene Fragen, Hinweise des Advisors. Der Kontext
einer Agenten-Sitzung ist nur ein Zwischenspeicher davon. Darum kann Factory ihn verkleinern, neu aufbauen oder an
einen anderen Agenten geben, ohne dass etwas verloren geht. Das gilt für jede Rolle und jeden Agenten gleich, ob
Claude Code, Codex oder ein anderer ACP-Agent. Factory baut dafür keine eigene Agent-Schleife (Entscheidung 5): Es
entscheidet, wann und womit eine Sitzung weitermacht; arbeiten tut immer der offizielle Agent.

Stand 2026-11-21: Factory zählt Tokens und Kosten jeder Antwort im Egress, je Lauf und je Zugang. Claude Code
komprimiert von sich aus kurz vor dem vollen Fenster. Der Advisor beginnt eine frische Sitzung mit Briefing (Aufgabe,
Plan des Agenten, seine bisherigen Hinweise), sobald seine Sitzung die Hälfte des Fensters belegt oder, ohne Bericht
des Agenten, etwa 150.000 Tokens bekommen hat. Eine Sandbox, die mit großem Kontext einschlafen würde, lässt ihren
Agenten vorher komprimieren (unten, Zeitpunkt; Schwelle in den Lebensdauer-Einstellungen, Standard 200.000
Tokens). Ab 60 % Füllstand bietet die Lauf-Ansicht über dem Eingabefeld „Compact now“ an.

Stand 2026-12-14: Ein Aufrufer kann eine Nachricht in einer neuen Sitzung beginnen lassen (`"session": "new"` an
`POST /api/runs/{id}/turns` und `send_message`): ohne Gespräch, ohne Briefing, in derselben Sandbox. Das ist für
Läufe gedacht, die immer wieder dieselbe Art Arbeit bekommen; was sie wissen müssen, steht im Arbeitsstand oder kommt
mit der Nachricht. Solange Agent oder Advisor arbeiten, gibt es keine neue Sitzung (409).

Bewusst zurückgestellt: Schwellen pro Rolle im Profil. Die festen Werte genügen, solange es nur Worker und Advisor
gibt; pro Profil lohnt es sich erst mit weiteren Rollen oder Agenten mit kleinem Fenster. Ebenso das Budget für den
Start einer Sitzung (Abschnitt 4 unten): Claude Code lädt Skills erst bei Bedarf und führt beim Start nur ihre
Beschreibungen. Bevor Factory hier etwas begrenzt, sollen die gemessenen Tokens der ersten Anfrage eines Laufs
zeigen, wie groß der Start wirklich ist.

**1. Für alle Agenten gleich messen.**

- Erste Quelle ist der ACP-Bericht des Agenten (`usage_update`: belegt, Fenstergröße, Kosten), wo der Adapter ihn
  liefert.
- Zweite Quelle, unabhängig vom Agenten: Jeder Modell-Request läuft über den Egress der Zentrale (Abschnitt 6). Die
  Antwort nennt die Tokens: Eingabe, aus dem Cache gelesen, in den Cache geschrieben, Ausgabe, und das Modell.
  Daraus ergeben sich Tokens und Kosten je Lauf, Rolle und Zugang, und der Füllstand einer Sitzung, wo der Agent
  ihn nicht meldet. Fenstergrößen und Preise pro Modell pflegt Factory in einer Tabelle.
- Kosten in Dollar: bei API-Keys echtes Geld, bei Abos der Gegenwert zu API-Preisen, damit sich Läufe vergleichen
  lassen. Für ein Abo sieht Factory nur den eigenen Anteil; Nutzung in anderen Werkzeugen erscheint nur in den
  Prozentwerten der Fenster, die der Anbieter für das ganze Konto meldet.

**2. Eine Richtlinie pro Rolle, eingestellt in Factory.** Jedes Profil hat Schwellen für den Füllstand: ab wann
gewarnt, ab wann komprimiert und ab wann an eine frische Sitzung übergeben wird. Factory liefert Standards mit, zum
Beispiel 60, 75 und 90 Prozent für den Worker und strengere für Advisor und Helfer. Die Richtlinie wird in Factory
eingestellt, nicht in der Konfiguration eines Agenten, damit sie für alle Agenten gleich gilt.

**3. Maßnahmen nach dem, was ein Agent kann.**

- **Komprimieren durch den Agenten:** Claude Code und Codex haben dafür einen eigenen Befehl (`/compact`). Ob ein
  Agent ihn hat, sieht Factory an den Befehlen, die er über ACP anbietet. Die eigene Komprimierung des Agenten
  bleibt eingeschaltet, als letzte Sicherung.
- **Übergabe an eine frische Sitzung**, für jeden Agenten: Die bisherige Sitzung schreibt eine Übergabe in einem
  festen Format (Ziel, Stand, Entscheidungen, nächste Schritte, offene Fragen). Factory ergänzt, was es selbst weiß:
  Aufgabe, Plan, Diff und Commits, offene Rückfragen, Hinweise des Advisors. Mit diesem Briefing startet eine neue
  Sitzung. So kann ein Lauf auch den Agenten wechseln, etwa von Claude Code zu Codex. Ist die alte Sitzung zu voll
  zum Schreiben, genügt Factorys eigener Teil.
- **Zeitpunkt:** nie mitten in einem Zug, nur zwischen zwei Zügen, und solange der Prompt-Cache noch warm ist:
  Dann liest das Komprimieren den Kontext zum Cache-Preis. Claude Code schreibt seinen Cache für eine Stunde, und
  sein ACP-Adapter komprimiert selbst nach 54 Minuten Leerlauf ab 200.000 Tokens. Eine Sandbox schläft aber schon
  nach 15 Minuten und beendet den Adapter dabei. Darum komprimiert Factory vor dem Schlafen, ab einer einstellbaren
  Schwelle (Standard 200.000 Tokens), sonst bezahlt die nächste Nachricht nach mehr als einer Stunde den ganzen
  Kontext ohne Cache. Erwogen und verworfen: die Sandbox nach 50 Minuten eigens zum Komprimieren zu wecken. Das
  hält bei einer Rückkehr innerhalb der Stunde den vollen Kontext, kostet aber ein zusätzliches Aufwecken; mit
  der hohen Schwelle lohnt sich der Unterschied nicht.
- Jede Maßnahme ist ein Event im Lauf (`context.compacted`, `context.handed_over`) mit Füllstand davor und danach,
  und sichtbar im Chat. Ein Mensch kann sie auch von Hand auslösen.

**4. Weniger hineinlassen.** Factory bestimmt, was eine Sitzung von Anfang an mitbekommt: Grundtext der Rolle,
Profilanweisungen, Skills, Helfer, MCP-Server. Dafür gilt ein Budget, das die Oberfläche pro Profil anzeigt. Skills
werden erst bei Bedarf geladen, große Werkzeugausgaben gekürzt, breite Suchen gehen an Helfer mit eigenem Kontext.

**5. Mehrere Agenten in einem Lauf.** Sitzungen tauschen keine Verläufe aus, sondern verdichtete Stände über
Factory. Jede Sitzung hat ihr eigenes Budget nach der Richtlinie ihrer Rolle. Der Advisor bekommt Briefing und neuen
Ausschnitt; erreicht seine Sitzung ihre Schwelle, beginnt er mit einem Briefing neu, statt weiter zu wachsen.

**6. Sichtbar machen.** Pro Lauf: Füllstand jeder Sitzung über die Zeit, Tokens und Kosten nach Rolle,
Komprimierungen und Übergaben, und was abgelaufene Caches gekostet haben. Pro Zugang: Factorys Anteil neben den
Fenstern des Anbieters. Daran zeigt sich, ob die Schwellen gut gewählt sind.

**Reihenfolge.** (1) Tokens und Kosten aus dem Egress erfassen (erledigt). (2) Den Advisor begrenzen (erledigt).
(3) Komprimieren vor dem Schlafen und von Hand (erledigt); Übergabe des Workers an eine frische Sitzung (erledigt
2026-12-02: nach einem Zug ab einer Schwelle in Tokens, Standard 400.000, oder von Hand; die alte Sitzung schreibt
die Übergabe, Factory ergänzt Aufgabe, Plan und Branch; ein schlafender Lauf übergibt nur Factorys Teil);
Richtlinie pro Rolle im Profil (offen). (4) Budget für das, was eine Sitzung mitbekommt (offen, erst messen).

## 6. Zugangsdaten

**Arten.** Abo-Token (Claude: `claude setup-token`, ein Jahr gültig; Codex: `auth.json`), API-Key, später
Cloud-Anbieter. Jede Art gehört einem User.

**Verleihen** (Entscheidung 6, umgesetzt 2026-12-18). Ein Lauf bekommt die Zugangsdaten, die er nennt; sonst die
seines Profils, wenn seine Person sie nutzen darf; sonst das Erste, was sie nutzen darf, aus Vorgabe, eigenem Abo und
geteiltem API-Key. Ein Abo ohne Besitzer nutzt kein Lauf. Dieselbe Regel prüfen der Server beim Start und bei jeder
Nachricht, die Fleet beim Aufwecken und das Exit bei jeder Anfrage an den Anbieter.

**Speichern.** Verschlüsselt, mit einem Schlüssel außerhalb der Datenbank. Nie loggen. Die Oberfläche zeigt nur
Metadaten: verbunden seit, gültig bis, zuletzt benutzt, „Trennen“.

**In der Sandbox.** Ziel ist, dass das Geheimnis die Sandbox gar nicht erreicht: Der Agent bekommt einen
Platzhalter, und der Egress-Proxy setzt den echten Token erst beim Verlassen ein. Ob die CLIs das mit Abo-Login
mitmachen, hat der Spike gezeigt: Eine Sandbox ohne Internet und mit Platzhalter-Token arbeitete über den Proxy
normal, angefragt wurden nur `/v1/messages` und `/api/hello`. Für Abo-Tokens ist dieser Aufbau nicht dokumentiert,
für API-Keys ist eine eigene Basis-URL üblich. Eine reine Domain-Allowlist schützt nicht, weil ein per Prompt-Injection verleiteter
Agent den Token auch über erlaubte Ziele hinausschicken kann (Gist, fremdes Repo, Paket-Upload).

Alternative ohne Proxy: Token direkt hineingeben (`CLAUDE_CODE_OAUTH_TOKEN`, ohne `--bare`), Sandbox nur
so lange wie nötig laufen lassen, und protokollieren, welcher Lauf welchen Token hatte.

**Stand 2026-11-20:** So gebaut. Die Zentrale hält die Zugangsdaten verschlüsselt (AES-256-GCM, Schlüssel in
eigener Datei). Jede Sandbox hängt in einem eigenen Docker-Netz ohne Ausgang, in dem nur das Gateway des Hosts
erreichbar ist; eine Firewall-Regel sperrt alle anderen Ports des Hosts. Das Gateway reicht alles über eine dritte
Link-Verbindung („egress“) an die Zentrale. Dort kommt in Modellanfragen der echte Token, alles andere geht als
Tunnel nur zu erlaubten Zielen (Allowlist oder „jede öffentliche Adresse“, nie private Adressen). Jede Anfrage
steht mit Lauf, Host, Ziel, Entscheidung, Bytes und Dauer im Protokoll, ohne Header und Inhalt. Der Abo-Token über
den Proxy funktioniert mit Claude Code; die Limits des Abos kommen aus den Antwort-Headern pro Zugangsdaten.

**Ziele pro Lauf** (steht seit 2026-12-13). Verweigert der Egress ein Ziel außerhalb der Allowlist, fragt der Lauf
im Gespräch und mit dem Event `reach.asked` (auch als Webhook), je Ziel einmal, höchstens zehn offene Fragen.
Entscheiden dürfen der Besitzer des Laufs und Admins: für diesen Lauf, immer (nur Admins, das Ziel kommt auf die
Allowlist) oder nein. Ein Aufrufer wie Workbench gibt Ziele schon beim Start mit (`reach`) oder erlaubt und entzieht
sie später über `POST /api/runs/{id}/reach`, auch ungefragt: höchstens 20 je Lauf, nur öffentliche Adressen, keine
Wildcard über eine ganze öffentliche Endung. Der Egress liest die Freigaben bei jeder Verbindung aus der Kopie des
Laufs in der Zentrale, sie gelten ab der nächsten Verbindung. Der Agent erfährt eine Entscheidung vor seiner
nächsten Nachricht; geweckt wird der Lauf davon nicht.

**Codex.** Codex erneuert seine Tokens selbst und schreibt sie in `auth.json`. Mehrere Sandboxes mit demselben
Konto würden sich gegenseitig ungültig machen, und mit Advisors laufen viele Codex-Sitzungen gleichzeitig. Darum
hält die Zentrale die Zugangsdaten und erneuert sie an einer Stelle; Sandboxes bekommen nur Platzhalter. Bis das
steht: ein Codex-Lauf pro User gleichzeitig.

**Außerdem pro Lauf:** ein kurzlebiges Git-Token für genau ein Repo (GitHub App), möglichst ebenfalls über den
Proxy, und die MCP-Konfiguration des Aufrufers mit einem Token, der nur für diesen Lauf gilt.

**Stand 2026-12-12:** Das Git-Token pro Lauf steht. Der Aufrufer gibt es beim Start mit (`github` in
`POST /api/runs`, etwa das Installation-Token seiner GitHub App) und erneuert es mit
`PUT /api/runs/{id}/github-token`. Es liegt wie die Zugangsdaten verschlüsselt in der Zentrale, an die Lauf-ID
gebunden, und geht nie in die Sandbox: Der Egress-Proxy schlägt es bei jeder Git-Anfrage neu nach, darum greift
eine Erneuerung ohne Neustart von Git oder Agent. Ein Lauf mit eigenem Token fällt nie auf das Token des Servers
zurück. Läuft es ab, scheitert der Lauf nicht: Der Agent arbeitet weiter, nur der Zugriff auf GitHub wartet (Git
bis zu einer Minute, dann eine klare Ablehnung; Push und PR mit 409 und `github_token_expired`), und das Log
bekommt einmal `github.token_expired`, auch als Webhook.

**Stand 2026-12-14:** Auch die MCP-Server pro Lauf stehen. Der Aufrufer gibt sie beim Start mit (`mcp` in
`POST /api/runs`: Name, HTTPS-Adresse, Header) und ersetzt die Liste mit `PUT /api/runs/{id}/mcp`, etwa um ein
Token zu tauschen; ändern dürfen Besitzer und Admins. Die Header liegen verschlüsselt in der Zentrale, an die
Lauf-ID gebunden, und werden mit dem Arbeitsstand vergessen. Der Agent bekommt die Server als HTTP-MCP-Server unter
`http://<gateway>/mcp/<name>`; das Gateway reicht die Anfrage an die Zentrale, die die Header einsetzt und per HTTPS
weiterschickt, Antworten und SSE ungepuffert zurück. Neue Header gelten ab der nächsten Anfrage, neue oder
entfernte Server ab der nächsten Sitzung. Die Werkzeuge laufen ohne Rückfrage (`mcp__<name>` in den verwalteten
Regeln), der Advisor bekommt keine. Lehnt der Server die Header ab (401/403), bekommt der Agent 403 mit einer klaren
Meldung statt einer Aufforderung zum OAuth-Login; ist er nicht erreichbar, 502. Ein eigenes, nur für den Lauf
gültiges Token stellt der Aufrufer selbst aus; Factory sorgt dafür, dass es die Sandbox nie erreicht.

**Limits.** Das 5-Stunden- und das Wochenlimit gelten pro User und Abo. Der Stand kommt im Event-Strom des Agenten
mit (Auslastung und Rücksetzzeit beider Fenster). Factory zeigt ihn und stellt Läufe in eine Warteschlange.

## 7. Events und Schnittstellen

**Event-Log pro Lauf als einzige Wahrheit:** nur anhängend, versioniert, fortlaufend nummeriert. Jeder Client kann
ab einer Position wieder einsteigen, ohne etwas zu verlieren. Chat, Webhooks und Nachlesen bauen darauf auf.
Gestreamt wird bis auf Token-Ebene.

Ausnahme seit 2026-12-14: Ein stehender Lauf (Abschnitt 4.1) verliert Züge, die älter als die eingestellte Frist
sind (Standard 30 Tage), immer ganze Züge, nie den letzten. Die Nummern laufen weiter, das Log beginnt also bei
einer späteren Nummer. Wer ab einer Position einsteigen will, die es nicht mehr gibt, bekommt ab dem ältesten
erhaltenen Ereignis, und dieses trägt `truncated: true`. Ein Log ohne Ende widerspräche dem Zweck des stehenden
Laufs; was weg ist, kann ein Client so erkennen statt es stillschweigend zu verpassen.

Zugänge, alle mit demselben Funktionsumfang:

| Zugang | Wofür |
|---|---|
| REST mit OpenAPI-Beschreibung | Läufe starten, Nachricht senden, Rückfrage beantworten, pausieren, beenden, Ergebnis holen; Hosts, Sandboxes, Umgebungen verwalten |
| SSE | Event-Strom eines Laufs, mit Wiedereinstieg ab Position |
| Webhooks | Statuswechsel an Aufrufer: gestartet, braucht Antwort, fertig, fehlgeschlagen |
| MCP-Server von Factory | jedes MCP-fähige Tool kann Läufe starten und verfolgen |
| SDK | aus der OpenAPI-Beschreibung erzeugt |

**Zwei Rückkanäle mit verschiedener Aufgabe:**

| Kanal | Wer sendet | Was | Verlässlichkeit |
|---|---|---|---|
| Event-Strom | Factory | alles, was technisch passiert | lückenlos, weil Factory mitschneidet |
| MCP-Server des Aufrufers | der Agent | fachliche Meldungen: Stand am Ticket, was gebaut und getestet wurde | so gut, wie der Agent sich an das Briefing hält |

**Zustände eines Laufs:** wartet in der Schlange, startet, läuft, braucht Antwort, pausiert, fertig,
fehlgeschlagen, abgebrochen. „Braucht Antwort“ ist ein eigener Zustand, damit ein Ticketsystem Rückfragen zeigen
und beantworten kann.

**Ergebnis eines Laufs:** Diff, Branch oder PR, Abschlussbericht, Vorschau-URL (ein Port der Sandbox, über Factory
weitergeleitet, nur für berechtigte User).

## 8. Oberfläche

React mit Vite als Single-Page-App, eingebettet ins Go-Binary. shadcn/ui, fertige Chat-Bausteine (z. B. Vercel AI
Elements oder assistant-ui) und ein fertiger Diff-Viewer. Eigenleistung ist die Anbindung an den Event-Strom.

Gliederung (seit 2026-12-18, Richtung F, `design/factory-ui-f/SPEC.md`): Factory ist ein Harness, in dem man
arbeitet. Die Seitenleiste hält **Projekte** mit ihren Läufen und „Braucht dich“; Startseite ist ein Composer für
den neuen Lauf. **Einstellungen** sind ein eigener Modus mit eigener Navigation (Du, Agenten, Anbindungen,
Infrastruktur, Server). Die frühere Übersicht wird dort zu „Betrieb“. Alles, was Factory steuert, bleibt einstellbar.

**Projekte:** ein Arbeitsraum in Factory, keine Planung. Name genügt zum Anlegen; ein GitHub-Repository (keins oder
eins) lässt sich jederzeit verbinden, wechseln oder trennen, laufende Läufe behalten ihres. Dazu Vorgaben für neue
Läufe (Profil, Maschine, MCP-Server), Anweisungen für jeden Lauf und, mit Repository, dessen Umgebung.

**Sichtbarkeit:** Projekte sind privat, der Besitzer lädt Leute ein. Läufe sind privat oder mit dem Projekt geteilt;
das Projekt gibt die Vorgabe (privat), der Besitzer des Laufs ändert sie je Lauf. Läufe ohne Projekt sind privat.
Wer einen geteilten Lauf sieht, darf lesen, schreiben und Rückfragen beantworten; löschen, Sichtbarkeit und Netz
entscheidet der Besitzer. Admins haben die Ansicht „Alle Läufe“, auch über private Projekte hinweg. Das gilt für Oberfläche, API und MCP gleich.

- **Arbeiten:** Lauf starten, Chat live, eingreifen, Rückfragen beantworten, Bilder anhängen, Diff, Dateien,
  Vorschau.
- **Betreiben:**
  - Hosts: Auslastung, Isolationsstufe, verwaiste Volumes
  - Sandboxes und Läufe: Zustand, Besitzer, stoppen, aufräumen
  - Umgebungen: Images pro Repo, bauen, Build-Log
  - Zugangsdaten: verbinden, trennen, Limits
  - Aufrufer: API-Schlüssel, Webhook-Ziele

## 9. Regeln der Anbieter (gelesen am 2026-11-19, geprüft am 2026-12-14)

### Anthropic / Claude Code

- `claude setup-token` erzeugt einen OAuth-Token mit einem Jahr Laufzeit, gedacht „for CI pipelines, scripts, or
  other environments where interactive browser login isn't available“. Er braucht Pro, Max, Ultra, Team oder
  Enterprise. Er kann nur Modellanfragen stellen, also weder Remote Control noch claude.ai-Connectoren.
  → https://code.claude.com/docs/en/authentication
- Übergabe über die Umgebungsvariable `CLAUDE_CODE_OAUTH_TOKEN`.
- **Kein `--bare`.** Bare mode liest weder OAuth noch `CLAUDE_CODE_OAUTH_TOKEN` und braucht einen API-Key.
  Anthropic will ihn künftig zum Standard für `-p` machen und empfiehlt ihn schon jetzt für Skripte; man muss ihn
  dann also ausdrücklich abschalten.
  → https://code.claude.com/docs/en/headless
- Agent SDK: „Unless previously approved, Anthropic does not allow third party developers to offer claude.ai login
  or rate limits for their products, including agents built on the Claude Agent SDK.“
  → https://code.claude.com/docs/en/agent-sdk/overview
- Consumer Terms (gültig ab 2025-10-08): kein Teilen von Logins oder Zugangsdaten; Zugriff „through automated or
  non-human means, whether through a bot, script, or otherwise“ nur mit API-Key oder wo Anthropic es ausdrücklich
  erlaubt; „Non-commercial use only“ für Pro und Max. Den Token aus `setup-token` beschreibt Anthropic selbst als
  Weg für „CI pipelines, scripts“; ob das ein Programm deckt, das einem Lauf auf Dauer Züge schickt, sagt die Doku
  nicht.
  → https://www.anthropic.com/legal/consumer-terms

### OpenAI / Codex

- Anmeldung per ChatGPT oder per API-Key. Mit ChatGPT-Login gelten die Kontingente des Plans.
- Auf einem Rechner ohne Browser: `codex login --device-auth` (beta) oder `~/.codex/auth.json` kopieren. Die Datei
  ist wie ein Passwort zu behandeln.
- Für Automatisierung nennt die Doku API-Keys den „recommended default“. Das ist eine Empfehlung, kein Verbot.
  ChatGPT Enterprise bietet daneben Zugangstoken für „trusted scripts, schedulers, and private CI runners“.
  → https://learn.chatgpt.com/docs/auth (vorher developers.openai.com/codex/auth)
- Programm „ChatGPT plan usage“ für Apps von Dritten: Open-Source- und lokal gehostete Apps sind abgedeckt,
  bezahlte oder gehostete Apps brauchen das Interessenformular.
  → https://developers.openai.com/siwc/token-sharing-open-source

### Was daraus folgt

| Fall | Einschätzung |
|---|---|
| Jemand betreibt Factory selbst und nutzt das eigene Abo für die eigene Arbeit | gedeckt, `setup-token` ist dafür dokumentiert |
| Ein Token für mehrere Personen, Account-Rotation bei Limits | nicht erlaubt, Factory bietet es nicht an |
| Ein Programm schickt dem Lauf einer Person mit deren Schlüssel regelmäßig Züge, der Lauf nutzt ihr Abo | Graubereich: `setup-token` ist für Skripte gedacht, die Consumer Terms erlauben automatisierten Zugriff aber nur mit API-Key oder ausdrücklicher Erlaubnis. Für solche Läufe API-Key oder Team/Enterprise; Pro und Max nur für die eigene, nicht gewerbliche Arbeit (eigene Lesart) |
| Jemand bietet Factory als bezahlten Dienst an, Kunden melden sich mit ihrem Abo an | nur mit Freigabe (Anthropic: vorher genehmigt; OpenAI: Formular). Gehört als Hinweis in die README |
| Firmeneinsatz | sauber mit Claude Team/Enterprise oder API-Keys (eigene Lesart, keine Rechtsberatung) |

## 10. Einordnung (Recherche 2026-11-19)

- **T3 Code** (MIT, TypeScript, https://github.com/pingdotgg/t3code): Server pro Maschine, Clients für Web, Desktop
  und Handy, Event-Log mit Wiedereinstieg, MCP-Server für fremde Tools, Anbindung vieler Agenten. Laut Doku ohne
  Isolation pro Lauf, ohne mehrere Personen mit eigenem Abo pro Server, ohne Verwaltung von Hosts. Als Abhängigkeit
  verworfen, als Vorbild für Event-Log und Agenten-Schnittstelle nützlich.
- **sandbox-agent** (Rivet, Apache-2.0, https://github.com/rivet-dev/agents): Rust-Daemon in der Sandbox mit
  HTTP/SSE-API für viele Agenten. Version 0.x, zuletzt umgezogen. Vergleichbar mit dem Runner.
- **coder/agentapi** (MIT, Go): HTTP-API über eine emulierte Terminal-Sitzung. Robust, aber wenig strukturierte
  Events.
- **Coder Agents:** eigene Agent-Schleife nur mit API-Keys, AGPL, Firewall nur mit Premium.
- **CRHQ** (https://crhq.ai): gehostet ab 299 $ im Monat, Auto-Rotation über Accounts ist nach den Regeln der
  Anbieter heikel.
- **oh-my-pi** (MIT, https://github.com/can1357/oh-my-pi, Recherche 2026-11-20): Coding-Agent mit Rollen pro Modell
  und Advisor, spricht ACP. Nutzt das Claude-Abo, indem es sich als Claude Code ausgibt. Vorbild für den Advisor
  (Abschnitt 5.1), nicht als Agent übernommen.
- **T3 Code als untere Schicht** (Prüfung 2026-11-20): Schnittstelle privat und täglich in Bewegung, eigene
  Verwaltung von Git, Arbeitskopien und Anmeldung, Events nach etwa einem Tag gelöscht. Bleibt Vorbild: Lauf als
  Baum aus Schritten und Subagenten, Fähigkeits-Flags pro Agent, Übergabe-Zusammenfassung beim Modellwechsel.
- **Weboberflächen als Anschauung:** siteboon/claudecodeui (AGPL), Vibe Kanban (wird laut README eingestellt).

Die Lücke, die Factory füllt: selbst gehostet, auf beliebigen Linux-Maschinen, mit Abo oder API-Key, und Lauf,
Arbeitsstand, Zugangsdaten, Events, Vorschau und MCP-Anbindung in einem Stück.

## 11. Vorgehen

1. **Spike (erledigt am 2026-11-19, Ergebnisse in `spike/README.md`):** Container mit gVisor, `claude` über den
   ACP-Adapter mit Abo-Token. Events, Fortsetzen in einem neuen Container und Token-Proxy funktionieren. Offen ist
   nur der Lauf mit API-Key.
2. **Runner und Host (erste Ausbaustufe steht, 2026-11-20):** `factory run`, `factory ps`, `factory gc` und der
   Runner in der Sandbox, dazu `factory serve` mit HTTP-API, Event-Strom und einer Arbeitsansicht im Browser. Ein
   Lauf über mehrere Sandboxes, warme Sandbox mit Leerlaufzeit, durchgehendes Event-Log, Aufräumen nach
   Abschnitt 4.1.
   Noch ohne Netzregeln, Proxy, Git und Dauerbetrieb als Dienst; Docker wird über die Kommandozeile angesprochen.
3. **Oberfläche „Arbeiten“ (steht, 2026-11-20):** React-Oberfläche im Binary; Chat mit Freigaben, Rückfragen,
   Steering, Stopp, Modell- und Moduswahl; Bilder aus der Zwischenablage; Änderungen, Dateien, Vorschau mit
   automatisch erzeugter Adresse.
4. **Übersicht und Einstellungen (steht, 2026-11-20):** Startseite, Agentenprofile (je Rolle Agent, Optionen,
   Zugangsdaten; Standard je Rolle; Auswahl im Composer), Zugangsdaten und Netzwerk in der Oberfläche.
5. **Advisor (steht, 2026-11-21):** zweite, nur lesende Sitzung im Runner (Werkzeuge Read, Glob, Grep; Rollen-
   und Profiltext als System-Prompt), nach jedem Zug mit dem Verlauf als Text. Bedenken und Blocker gehen als eigener
   Zug an den Worker (einmal je Zug eines Menschen), Kleinigkeiten mit der nächsten Nachricht. Offen: Codex als
   Advisor mit eigenem Zugang.
6. **Zentrale und Hosts trennen** (Abschnitt 3.1). Steht seit 2026-11-20: eigene Verbindung mit Zertifikaten,
   Beitritt per Einmal-Befehl, Sperren, Live-Ansicht jeder Verbindung, Läufe und Event-Log zentral gespiegelt,
   Vorschau über die Zentrale, Einstellungen über die Oberfläche. Seit 2026-11-20 auch Zugangsdaten zentral mit
   Egress über die Zentrale (Abschnitt 6), und HTTPS mit eigenen Zertifikaten (Abschnitt 3.1). Seit
   2026-11-21: Anmeldung mit Passkeys und API-Schlüsseln; das Sandbox-Image baut der Server aus dem mitgelieferten
   Dockerfile, Hosts laden es über ihre eigene Verbindung (Einstellungen → Sandbox image). Offen: Firewall für den
   Host selbst.
7. **Nach außen (steht, 2026-11-21):** MCP-Server unter `/mcp` (Läufe starten, abwarten, Anfragen beantworten,
   Änderungen lesen), API-Schlüssel, Webhooks mit HMAC-Signatur, Wiederholungen und Zustellprotokoll, Herkunft
   (`source`) am Lauf für Tickets. Seit der Git-Anbindung (Schritt 8) auch der PR zurück an das Ticket.
8. **Git-Anbindung (steht, 2026-11-21):** Ein Lauf kann in einem GitHub-Repo arbeiten. Die Sandbox klont es beim
   ersten Start und arbeitet auf einem eigenen Branch (`factory/<Lauf>`). Git spricht dabei nur mit dem Gateway des
   Hosts; die Zentrale setzt das GitHub-Token (fein granuliertes PAT, im Tresor) nur für das Repo des Laufs ein und
   lässt einen Push nur auf dessen Branch zu, alle anderen Refs, Tags und fremden Repos werden abgewiesen. Fremde
   öffentliche Repos lassen sich ohne Token holen, wenn die Allowlist `github.com` erlaubt. In der Oberfläche:
   Repo-Auswahl beim Start, Tab „Branch“ mit Commits, Uncommittetem, Commit, Push und PR; der PR bekommt die letzte
   Zusammenfassung des Agenten und einen Verweis auf Lauf und Ticket. Auch über API, MCP (`open_pull_request`) und
   Webhooks (`git.pushed`, `pull_request.opened`). Ein Push des Agenten selbst ist ebenfalls ein
   `git.pushed`, und vor dem Löschen eines Arbeitsstands wird nicht Gepushtes gesichert. Seit 2026-12-12 kann
   der Aufrufer jedem Lauf ein eigenes, kurzlebiges Token geben und erneuern (Abschnitt 6); eine eigene GitHub
   App in Factory gibt es nicht.
9. **Mehrere Personen, Härten.** Einladungen mit Passkey stehen seit 2026-11-21.
10. **Kontext-Management** (Abschnitt 5.2, steht in Teilen seit 2026-11-21): Tokens und Kosten aus dem Egress je
    Lauf und Zugang, Advisor mit frischer Sitzung und Briefing, Komprimieren vor dem Schlafen und von Hand, Übergabe
    des Workers an eine frische Sitzung (seit 2026-12-02). Offen: Richtlinie pro Rolle, Budget für den Start einer
    Sitzung.
11. **Speicher und viele Läufe** (Abschnitt 4.3): Meldungen, Start der Vorschau per Knopf, Stopp der App, zram
    die Warteschlange über alle Hosts, `factory app` für den Agenten und das Aufräumen nach seinem Zug stehen seit
    2026-12-03. Offen: Umzug schlafender Läufe zwischen Hosts, Stopp von Apps, die ein Mensch gestartet und nicht
    mehr angesehen hat.

## 12. Offene Fragen

- Abo über den Proxy: so gebaut und in Betrieb. Dokumentiert ist für Abo-Tokens nur der direkte Weg; geht der
  Proxy-Weg einmal nicht mehr, ist der direkte Weg die Rückfalllösung (Abschnitt 6).
- Allowlist: Standard sind Git-Hoster und Paket-Registries. MCP-Server eines Laufs brauchen keinen Eintrag
  (Abschnitt 6).
- Domains: welche für die Oberfläche, welche getrennte für die Vorschau, bei welchem DNS-Anbieter (für das
  Wildcard-Zertifikat).
- Erstes Repo als Testfall und erster Aufrufer.
- Kontext aus dem Egress messen: Helfer des Agenten (Subagenten) schicken eigene Requests über denselben Weg. Der
  Füllstand der Hauptsitzung lässt sich nur ablesen, wenn sich ihre Requests von denen der Helfer unterscheiden
  lassen. Bis das geklärt ist, bleibt der ACP-Bericht die Quelle für den Füllstand, der Egress die für Tokens und
  Kosten.
- Wie lange hält der Prompt-Cache bei Claude Code und Codex mit Abo? Davon hängt ab, wann sich Komprimieren vor dem
  Schlafen lohnt.

## 13. Name

Arbeitsname ist „Factory“. Bekanntes Problem: Factory AI (factory.ai) ist ein Anbieter von Coding-Agenten im selben
Feld. Vor der Veröffentlichung von Repo und Paketen entscheiden, ob der Name bleibt.

## 14. Abgrenzung und Bezug zu `w11k/projects`

Factory kennt keine Themen oder Todos. Es kennt Hosts, Sandboxes, Umgebungen, Projekte und Läufe (Repo, Branch,
Agent, User, Auftrag, Events, Ergebnis). Ein Projekt in Factory ist ein Arbeitsraum (Repository, Vorgaben,
Anweisungen, Leute), keine Planung; die Bedeutung kommt weiter vom Aufrufer. Ein Aufrufer wie workbench kann seine
Läufe einem Factory-Projekt zuordnen, muss aber nicht.

`docs/plan.md` in `w11k/projects` sieht in Abschnitt 10 („Agent hand-off“) einen Runner-Adapter vor, mit der offenen
Frage „Claude Agent SDK in our own sandbox, or trigger existing agents?“. Factory wäre die Antwort: Projects ruft
die API auf, gibt Aufgabe, Briefing und MCP-Zugang hinein und bekommt Events, Bericht und PR zurück. Ins
Projects-Repo gehört dann nur ein kurzes ADR mit Verweis hierher.
