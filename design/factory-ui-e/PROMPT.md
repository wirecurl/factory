Du baust die Web-Oberfläche von Factory nach einem neuen Design um. Das Design liegt im Ordner `design/factory-ui-e/` (falls er woanders liegt, such nach `SPEC.md`). Die Oberfläche bleibt englisch.

## Zuerst lesen

1. `design/factory-ui-e/SPEC.md` vollständig. Dort stehen der Aufbau der Shell, die visuellen Regeln und was noch nicht entworfen ist.
2. Die Screenshots in `design/factory-ui-e/screenshots/`, mindestens `overview-busy-1434-dark.png`, `run-busy-1434-dark.png`, `run-busy-2436-dark.png`, `run-quiet-1434-dark.png`, `machines-busy-1434-dark.png`, `profile-busy-1434-dark.png`.
3. `design/factory-ui-e/tokens.css`.
4. Die bestehende Frontend-Struktur im Repository: Routing, Layout-Komponenten, vorhandene shadcn/ui-Komponenten, Theme-Setup, wie Live-Daten ankommen.

Die HTML-Dateien in `preview/` sind statische Referenzen. Lies ihr Markup, wenn du genaue Abstände, Größen oder die Struktur eines Bausteins brauchst. Übernimm weder ihr CSS noch ihre Klassennamen; sie stammen aus einem Mockup-Werkzeug. Die Dateien in `canvas-source/` brauchst du nur, um Beispieldaten nachzuschlagen.

## Was du baust

Setze die Richtung „E · Control plane" mit React, Tailwind v4 und shadcn/ui um, für die Gesprächsteile mit den vorhandenen Vercel AI Elements. Nutze vorhandene Komponenten und Datenquellen des Repositories; erfinde keine neue API. Wo das Design Daten zeigt, die das Backend noch nicht liefert, sag es mir und lass die Stelle weg, statt Platzhalter zu zeigen.

Arbeite in dieser Reihenfolge und halte nach jedem Schritt an, damit ich es mir ansehen kann:

1. **Tokens und Theme.** Übertrage die Werte aus `tokens.css` in das Tailwind- und shadcn-Theme (dunkel und hell). Schrift Fira Sans und Fira Code.
2. **Shell.** Hauptnavigation, zweite Navigation, Werkzeugleiste, Statusleiste. Die zweite Navigation bekommt ihren Inhalt vom aktiven Bereich.
3. **Runs in der zweiten Navigation** mit Live-Daten: Gruppen nach Zustand, aktuelle Tätigkeit bei aktiven Runs, Maschinen und Warteschlange im Fuß.
4. **Run-Seite.** Kopf mit Icon-Aktionen, Metadaten-Zeile aus Chips, Gespräch, Ergebnisbereich mit Changes, Files, Preview, Terminal. Dazu die Variante ohne Änderungen.
5. **Overview.**
6. **Machines.**
7. **Profil-Seite.**
8. Die übrigen Bereiche nach demselben Muster, erst nach Rücksprache mit mir.

## Regeln, die nicht verhandelbar sind

- Monochrom, keine Akzentfarbe. Nur Diff-Zeilen sind getönt.
- Keine Trennlinien zwischen Spalten, unter Köpfen oder zwischen Zeilen. Gliederung über die drei Flächenstufen und über randlose Boxen.
- Flächenreihenfolge: Inhalt am dunkelsten, zweite Navigation heller, Hauptnavigation am hellsten.
- Runde Elemente (Pillen, große Radien), aber bündiges Layout. Keine schwebenden, abgerundeten Container für ganze Spalten.
- Kein invertierter aktiver Navigationseintrag, keine farbigen Kanten oder Streifen, keine runden Zähler-Badges.
- Aktionen sind Icon-Buttons mit Tooltip und Tastenkürzel. Text nur auf der einen Hauptaktion einer Seite und auf den Antwort-Buttons einer Rückfrage.
- Keine dauerhafte Metadaten-Spalte rechts auf der Run-Seite und keine Schritt- oder Tab-Leiste unter dem Titel.
- Icons aus lucide-react; `icons.svg` zeigt nur, welches Motiv gemeint ist.

## Womit du prüfst

- Fenstergrößen 1434×1480, 2436×1480 und 1440×900.
- Zwei Datenlagen: ein voller Server (mehrere aktive Runs, offene Rückfragen, Pull Requests) und ein dünner Server (viele kleine, schlafende Runs ohne Repository und ohne Pull Request). Keine leeren Spalten, keine leeren Flächen, nicht zehnmal derselbe Satz untereinander.
- Dunkles und helles Theme. Das helle Theme ist im Design nur stichprobenartig geprüft; melde, wo Kontraste nicht reichen (Text mindestens 4,5:1).
- Vergleiche jeden fertigen Screen mit dem passenden Screenshot und nenne mir die Abweichungen.

## Wann du fragst statt zu entscheiden

- Wenn ein Bereich in `SPEC.md` unter „Not designed yet" steht.
- Wenn das Design etwas zeigt, das das Backend nicht hergibt.
- Wenn eine Regel oben mit einer vorhandenen Komponente kollidiert.

Fang mit dem Lesen an und gib mir dann eine kurze Liste: welche vorhandenen Komponenten du weiterverwendest, welche du ersetzt und wo Daten fehlen. Erst danach Schritt 1.
