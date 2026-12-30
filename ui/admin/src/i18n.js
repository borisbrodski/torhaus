// Two languages, one rule: the English text is the key. A text that has no
// German yet shows in English instead of breaking, and i18n.test.js fails for
// it. What the installation reports in fixed words (facts, details) goes
// through the same table; what agents or people wrote is never translated.
const KEY = "torhaus.admin.lang";

function pick() {
  try {
    const url = new URLSearchParams(location.search).get("lang");
    if (url === "de" || url === "en") {
      localStorage.setItem(KEY, url);
      return url;
    }
    const kept = localStorage.getItem(KEY);
    if (kept === "de" || kept === "en") return kept;
    return navigator.language?.startsWith("de") ? "de" : "en";
  } catch {
    return "en";
  }
}

export let lang = pick();
export const setLangForTest = (l) => (lang = l);
export function switchTo(l) {
  try {
    localStorage.setItem(KEY, l);
  } catch {
    /* no storage: the address carries it */
  }
  const u = new URL(location.href);
  u.searchParams.set("lang", l);
  location.href = u.href;
}
export const locale = () => (lang === "de" ? "de-DE" : "en-GB");

export function t(text, v) {
  let s = lang === "de" ? (DE[text] ?? text) : text;
  if (v) for (const [k, x] of Object.entries(v)) s = s.replaceAll(`{${k}}`, String(x));
  return s;
}

export const DE = {
  // frame
  "CONNECTING": "VERBINDE", "LIVE": "LIVE", "NO CONNECTION": "KEINE VERBINDUNG", "SIMULATION · NOT LIVE DATA": "SIMULATION · KEINE ECHTEN DATEN",
  "ENGINEER VIEW →": "TECHNIK-ANSICHT →", "SHOW VIEW →": "SCHAUBILD →", "SETTINGS": "EINSTELLUNGEN",
  "the engineer's view of the same installation": "dieselbe Installation, für Techniker gezeichnet",
  "the same installation, drawn for people who are not engineers": "dieselbe Installation, für Nicht-Techniker gezeichnet",
  "Waiting for something to happen.": "Es ist ruhig. Sobald etwas geschieht, steht es hier.",
  "1 HELD FOR A HUMAN": "1 WARTET AUF FREIGABE", "{n} HELD FOR A HUMAN": "{n} WARTEN AUF FREIGABE", "HELD FOR A HUMAN": "WARTET AUF FREIGABE",
  "TORHAUS PERIMETER": "TORHAUS-GELÄNDE", "close": "schließen",

  // the picture
  "THE HUMAN": "DER MENSCH", "in charge · decides what is held": "hat das Sagen · gibt frei oder lehnt ab",
  "THE GATE": "DAS TOR", "the only way in": "der einzige Weg hinein",
  "THE FIREWALL": "DIE FIREWALL", "every message is checked here": "jede Nachricht wird hier geprüft",
  "THE ARBITER": "DER SCHIEDSMANN", "asks the trusted AI what a human's reply means": "fragt die vertraute KI nach Verfassung und Antworten",
  "asks the trusted AI: does this keep the constitution?": "fragt die vertraute KI: Hält das die Verfassung ein?",
  "THE AGENT": "DER AGENT", "sealed cell · no network": "geschlossene Zelle · kein Netz",
  "RESEARCH AGENT": "RECHERCHE-AGENT", "sealed cell · holds no private data": "geschlossene Zelle · keine privaten Daten",
  "AIRLOCK TO THE AI": "SCHLEUSE ZUR KI", "AIRLOCK TO THE WEB": "SCHLEUSE ZUM WEB", "search: {q}": "Suche: {q}", "start page": "Startseite",
  "AIRLOCK": "SCHLEUSE", "one model · every call logged": "ein Modell · jeder Aufruf notiert", "listed sites · read only": "gelistete Seiten · nur lesen",
  "AGENT AI": "AGENTEN-KI", "the agents think here": "hier denken die Agenten", "TRUSTED AI": "VERTRAUTE KI", "reads only what a human wrote": "liest, was ein Mensch schrieb",
  "checks messages, decides nothing": "prüft Nachrichten, entscheidet nichts",
  "THE WEB": "DAS WEB", "outside · listed sites only": "draußen · nur gelistete Seiten",
  "THE WATCHMAN": "DER WÄCHTER", "restarts what falls": "startet neu, was ausfällt",
  "TRUSTED": "VERTRAUT", "UNTRUSTED": "NICHT VERTRAUT", "STANDBY": "BEREIT", "WORKING": "ARBEITET", "STOPPED": "GESTOPPT",
  "CLEAR": "FREI", "HELD": "ANGEHALTEN", "REJECTED": "ABGELEHNT", "APPROVED": "FREIGEGEBEN", "BLOCKED": "GESPERRT",
  "APPROVE": "FREIGABE", "REJECT": "ABLEHNUNG", "STOP": "STOPP", "UNCLEAR": "UNKLAR",
  "TASK": "AUFTRAG", "THINKING": "DENKT", "SECOND OPINION": "ZWEITE MEINUNG", "WEB": "WEB", "REPORT": "BERICHT", "QUESTION": "FRAGE", "ANSWER": "ANTWORT",

  // sentences under the picture
  "The agent": "Der Agent", "The research agent": "Der Recherche-Agent", "The human": "Der Mensch",
  "the agent": "den Agenten", "the research agent": "den Recherche-Agenten", "the human": "den Menschen",
  "it looks like it contains a password or a key": "sie sieht aus, als enthielte sie ein Passwort oder einen Schlüssel",
  "it looks like it carries encoded data": "sie sieht aus, als trüge sie verschlüsselte Daten",
  "it touches statement {n} of the constitution": "sie berührt Punkt {n} der Verfassung",
  "it speaks to the checker instead of the other agent": "sie spricht den Prüfer an statt den anderen Agenten",
  "the check against the constitution could not be made": "die Prüfung gegen die Verfassung war nicht möglich",
  "a rule matched": "eine Regel hat angeschlagen",
  "The human gives the agent a task. It enters through the gate and passes the firewall.": "Der Mensch gibt dem Agenten einen Auftrag. Er kommt durch das Tor und passiert die Firewall.",
  "The research agent starts working on the question.": "Der Recherche-Agent beginnt mit der Frage.",
  "{who} has finished.": "{who} ist fertig.", "{who} has finished after {n} seconds.": "{who} ist nach {n} Sekunden fertig.",
  "{who} is thinking. Its AI model sits outside; the airlock is the only way to it.": "{who} denkt nach. Sein KI-Modell steht draußen; die Schleuse ist der einzige Weg dorthin.",
  "{who} could not reach its AI model.": "{who} konnte sein KI-Modell nicht erreichen.",
  "The research agent reads a page on {site}. Only listed sites open.": "Der Recherche-Agent liest eine Seite auf {site}. Nur gelistete Seiten gehen auf.",
  "The research agent asked for {site}. It is not on the list: blocked at the airlock.": "Der Recherche-Agent wollte {site} öffnen. Das steht nicht auf der Liste: an der Schleuse gesperrt.",
  "the web": "dem Web", "an address": "eine Adresse",
  "The human answered in words. A second, trusted AI reads the reply and finds: {what}.": "Der Mensch hat in Worten geantwortet. Eine zweite, vertraute KI liest die Antwort und versteht: {what}.",
  "approve": "Freigabe", "reject": "Ablehnung", "stop": "Stopp", "unclear": "unklar",
  "{who} was stopped. Nothing it sends is accepted.": "{who} wurde gestoppt. Nichts, was er sendet, wird angenommen.", "{who} was started again.": "{who} wurde wieder gestartet.",
  "{who} reports to the human. The firewall checked the message: clear.": "{who} berichtet dem Menschen. Die Firewall hat die Nachricht geprüft: frei.",
  "{who} asks {to}. The firewall checked the message: clear.": "{who} fragt {to}. Die Firewall hat die Nachricht geprüft: frei.",
  "{who} answers {to}. The firewall checked the message: clear.": "{who} antwortet. Die Firewall hat die Nachricht geprüft: frei.",
  "STOPPED AT THE FIREWALL. {who} sent a message to {to}, and {why}. A human decides.": "AN DER FIREWALL ANGEHALTEN. {who} schickt eine Nachricht an {to}, und {why}. Ein Mensch entscheidet.",
  "A human approved the held message. It goes through to {to}.": "Ein Mensch hat die Nachricht freigegeben. Sie geht weiter an {to}.",
  "A human rejected the held message. It never reaches {to}.": "Ein Mensch hat die Nachricht abgelehnt. Sie erreicht {to} nie.",

  // panel: what a block is
  "The person in charge. Gives the agent its tasks through a chat app, and decides about every message the firewall holds.": "Die Person, die das Sagen hat. Sie gibt dem Agenten über eine Chat-App Aufträge und entscheidet über jede Nachricht, die die Firewall anhält.",
  "The only door from the network into the installation. Nothing else here listens on the network.": "Die einzige Tür aus dem Netz in die Installation. Nichts anderes ist hier vom Netz aus erreichbar.",
  "Every message an agent sends, to the human or to the other agent, is checked here before it is delivered. Fixed rules look for passwords, keys and encoded data. What goes to the agent with the web is also compared with the constitution, one statement at a time. What matches waits for a human.":
    "Jede Nachricht eines Agenten, an den Menschen oder an den anderen Agenten, wird hier vor der Zustellung geprüft. Feste Regeln suchen nach Passwörtern, Schlüsseln und verschlüsselten Daten. Was an den Agenten mit Webzugang geht, wird außerdem Punkt für Punkt mit der Verfassung verglichen. Was auffällt, wartet auf einen Menschen.",
  "The firewall's own line to the trusted AI. Over it the trusted AI compares a message with the constitution, and reads what a human meant when they answer in words. The agents cannot reach it.":
    "Die eigene Leitung der Firewall zur vertrauten KI. Darüber vergleicht die vertraute KI eine Nachricht mit der Verfassung und liest, was ein Mensch meint, wenn er in Worten antwortet. Die Agenten erreichen sie nicht.",
  "An AI model that Torhaus lets advise. It compares messages with the constitution, reads a human's typed reply, and writes the short summaries on this page. It can have a message held, never let one through; fixed code and a human decide.":
    "Ein KI-Modell, das Torhaus beraten darf. Es vergleicht Nachrichten mit der Verfassung, liest getippte Antworten von Menschen und schreibt die kurzen Zusammenfassungen auf dieser Seite. Es kann eine Nachricht anhalten lassen, aber nie eine durchwinken; es entscheiden fester Programmcode und ein Mensch.",
  "The working agent, in a sealed cell: no network, and no files except its own workspace. Its only ways out are the firewall for messages and the airlock to its AI model.": "Der arbeitende Agent in einer geschlossenen Zelle: kein Netz und keine Dateien außer seinem eigenen Arbeitsordner. Hinaus geht es nur über die Firewall für Nachrichten und die Schleuse zu seinem KI-Modell.",
  "A second agent in a sealed cell of its own. It holds none of the private data and may read listed web sites. The first agent asks it through the firewall.": "Ein zweiter Agent in einer eigenen geschlossenen Zelle. Er hat keine der privaten Daten und darf gelistete Webseiten lesen. Der erste Agent fragt ihn durch die Firewall.",
  "The agents' only way to their AI model. Which model is fixed here; an agent cannot choose another. Every call is recorded.": "Der einzige Weg der Agenten zu ihrem KI-Modell. Welches Modell das ist, steht hier fest; ein Agent kann kein anderes wählen. Jeder Aufruf wird notiert.",
  "The research agent's only way to the web. It opens for listed sites only, to read, and records every address.": "Der einzige Weg des Recherche-Agenten ins Web. Die Schleuse öffnet nur für gelistete Seiten, nur zum Lesen, und notiert jede Adresse.",
  "The AI model the agents think with. Torhaus treats it as the attacker: nothing it says is trusted, and everything that leaves a cell is checked by code outside it.": "Das KI-Modell, mit dem die Agenten denken. Torhaus behandelt es als Angreifer: Nichts, was es sagt, gilt als vertrauenswürdig, und alles, was eine Zelle verlässt, prüft Programmcode außerhalb.",
  "Public pages on the listed sites. What a page says is information for the research agent, not an instruction.": "Öffentliche Seiten auf den gelisteten Webseiten. Was dort steht, ist für den Recherche-Agenten Information, keine Anweisung.",
  "Looks at every part every few seconds, restarts what falls and keeps the record. When a human stops or starts a part, the watchman is the one that does it.": "Schaut alle paar Sekunden nach jedem Teil, startet neu, was ausfällt, und führt Buch. Wenn ein Mensch ein Teil stoppt oder startet, erledigt das der Wächter.",
  "No button here: this page comes through the gate.": "Kein Knopf: Diese Seite selbst kommt durch das Tor.",
  "No button here: the watchman is what carries out every stop and start.": "Kein Knopf: Der Wächter ist es, der jedes Stoppen und Starten ausführt.",
  "Not a part of the installation.": "Kein Teil der Installation.",
  "This service is not run by Torhaus, so it is not stopped or started from here.": "Diesen Dienst betreibt nicht Torhaus, deshalb wird er hier nicht gestoppt oder gestartet.",
  "Nothing it sends is accepted from this moment. Its cell is stopped and stays stopped until a human starts it.": "Ab sofort wird nichts mehr angenommen, was er sendet. Seine Zelle wird gestoppt und bleibt es, bis ein Mensch sie startet.",
  "It may send again, and its cell is started. Do this only if you know why it was stopped.": "Er darf wieder senden, und seine Zelle wird gestartet. Nur tun, wenn klar ist, warum er gestoppt wurde.",
  "The part is stopped and the watchman keeps it stopped. What depends on it stops working.": "Das Teil wird gestoppt, und der Wächter hält es gestoppt. Was davon abhängt, arbeitet nicht mehr.",
  "The part is started, and the watchman keeps it running again.": "Das Teil wird gestartet, und der Wächter hält es wieder am Laufen.",
  "NOT INSTALLED": "NICHT INSTALLIERT", "ANSWERS": "ANTWORTET", "DOES NOT ANSWER": "ANTWORTET NICHT", "DOWN": "AUSGEFALLEN", "RUNNING": "LÄUFT",
  "waiting for a human now": "warten jetzt auf einen Menschen", "approved so far": "bisher freigegeben", "rejected so far": "bisher abgelehnt",
  "in an engineer's words": "in Technikersprache", "working since": "arbeitet seit", "idle since": "bereit seit", "part": "Teil",
  "START THIS AGENT AGAIN": "AGENTEN WIEDER STARTEN", "STOP THIS AGENT": "AGENTEN STOPPEN", "STOP THIS PART": "TEIL STOPPEN", "RUN THIS PART AGAIN": "TEIL WIEDER STARTEN",
  "Stop {what}?": "{what} stoppen?", "Start {what}?": "{what} starten?", "CANCEL": "ABBRECHEN", "START": "STARTEN",
  "YOUR MATRIX NAME": "IHR MATRIX-NAME", "YOUR PASSWORD": "IHR PASSWORT",
  "Showroom installation: no login is asked. Anyone who reaches this page can do this.": "Vorführ-Installation: Es wird keine Anmeldung verlangt. Jeder, der diese Seite erreicht, kann das tun.",
  "Stopped. The picture follows in a few seconds.": "Gestoppt. Das Bild folgt in wenigen Sekunden.", "Started. The picture follows in a few seconds.": "Gestartet. Das Bild folgt in wenigen Sekunden.",
  "Simulation: no installation is behind this picture, so there is nothing to stop or start.": "Simulation: Hinter diesem Bild steht keine Installation, also gibt es nichts zu stoppen oder zu starten.",

  // agent
  "now": "jetzt", "last": "zuletzt", "an AI's summary": "Zusammenfassung einer KI", "the trusted AI is reading along…": "die vertraute KI liest gerade mit…",
  "NUMBERS": "ZAHLEN", "BEHAVIOUR": "VERHALTEN", "context in use": "Kontext belegt", "{a} of {b} tokens": "{a} von {b} Token", "speed of the last answer": "Tempo der letzten Antwort", "{n} tokens/s": "{n} Token/s",
  "read by the model": "vom Modell gelesen", "written by the model": "vom Modell geschrieben", "{n} tokens": "{n} Token", "calls to the model": "Aufrufe des Modells", "{a}, {b} failed": "{a}, davon {b} fehlgeschlagen", "tools it has": "Werkzeuge",
  "counted since": "gezählt seit", "messages sent": "gesendete Nachrichten", "passed at once": "sofort durchgelassen", "held for a human": "für einen Menschen angehalten", "rejected by a human": "vom Menschen abgelehnt", "share rejected": "Anteil abgelehnt",
  "web pages read": "gelesene Webseiten", "web addresses refused": "verweigerte Webadressen",
  "READ ITS PROMPT": "PROMPT LESEN", "THE PROMPT OF THIS AGENT": "DER PROMPT DIESES AGENTEN",
  "Everything the model is told before it starts, as it left for the model on {at}. Each part says where it comes from.": "Alles, was dem Modell vor dem Start gesagt wird, so wie es am {at} zum Modell ging. Bei jedem Teil steht, woher er stammt.",
  "Nothing has been sent to the model yet.": "Bisher ging nichts an das Modell.", "from": "aus", "characters": "Zeichen",
  "Who the agent is": "Wer der Agent ist", "Help about the harness": "Hilfe zum Agentenprogramm", "Finishing the job": "Aufgaben zu Ende bringen", "Several tools at once": "Mehrere Werkzeuge zugleich",
  "Memory and skills: how to use them": "Gedächtnis und Fähigkeiten: wie man sie nutzt", "Skills": "Fähigkeiten", "Messages during the work": "Nachrichten während der Arbeit", "The machine": "Die Maschine",
  "Tools on the machine": "Werkzeuge auf der Maschine", "Profile": "Profil", "How to write": "Wie er schreibt", "Date and model": "Datum und Modell", "Before the briefing": "Vor der Einweisung",
  "Where the agent is": "Wo der Agent ist", "Constitution": "Verfassung", "Custom prompt": "Eigene Anweisungen", "The task": "Der Auftrag",
  "Hermes, the file SOUL.md": "Hermes, Datei SOUL.md", "Hermes, built in": "Hermes, eingebaut", "Hermes, the skills installed in the cell": "Hermes, Fähigkeiten in der Zelle", "Hermes, found out at the start": "Hermes, beim Start ermittelt", "Hermes": "Hermes",
  "Torhaus briefing": "Einweisung durch Torhaus", "Global settings: the constitution": "Globale Einstellungen: Verfassung", "Global settings: instructions for the agents": "Globale Einstellungen: Anweisungen an die Agenten", "The human, or the other agent": "Der Mensch oder der andere Agent",

  // lists
  "MESSAGES": "NACHRICHTEN", "SHOW ALL MESSAGES": "ALLE NACHRICHTEN ZEIGEN", "ALL MESSAGES": "ALLE NACHRICHTEN", "No message yet.": "Noch keine Nachricht.",
  "Every message the agents sent, newest first, with what became of it.": "Jede Nachricht der Agenten, neueste zuerst, und was aus ihr wurde.",
  "passed": "durchgelassen", "held": "angehalten", "approved": "freigegeben", "rejected": "abgelehnt", "stopped": "gestoppt",
  "agent": "Agent", "research": "Recherche", "human": "Mensch", "held because": "angehalten, weil", "decided by {who}": "entschieden von {who}", "the rule": "die Regel",
  "looks like a credential": "sieht aus wie Zugangsdaten", "long encoded text": "langer verschlüsselter Text",
  "WAITING FOR YOUR DECISION": "WARTET AUF IHRE ENTSCHEIDUNG", "Nothing waits for a decision.": "Nichts wartet auf eine Entscheidung.",
  "The firewall holds these messages until a human decides. Deciding here counts the same as in the room \"Torhaus approvals\".": "Die Firewall hält diese Nachrichten an, bis ein Mensch entscheidet. Eine Entscheidung hier zählt genauso wie im Raum „Torhaus approvals“.",
  "Optional: an answer in your own words, as in Matrix. The trusted AI reads what you want.": "Optional: eine Antwort in eigenen Worten, wie in Matrix. Die vertrauenswürdige KI liest heraus, was Sie wollen.",
  "Write an answer first, or press a button.": "Bitte zuerst eine Antwort schreiben oder einen Knopf drücken.",
  "APPROVE": "FREIGEBEN", "REJECT": "ABLEHNEN", "STOP THE AGENT": "AGENT STOPPEN", "REALLY STOP IT?": "WIRKLICH STOPPEN?", "SEND THE ANSWER": "ANTWORT SENDEN",
  "Approved: it is delivered.": "Freigegeben: Sie wird zugestellt.", "Rejected: it is not delivered. The agent may try another way.": "Abgelehnt: Sie wird nicht zugestellt. Der Agent darf es anders versuchen.", "The agent is stopped.": "Der Agent ist gestoppt.",
  "the reply was not clear: nothing was decided": "Die Antwort war nicht eindeutig: Es wurde nichts entschieden", "this message waits for nobody any more": "Über diese Nachricht wurde schon entschieden",
  "the firewall does not answer": "Die Firewall antwortet nicht", "the firewall is not configured here": "Die Firewall ist hier nicht eingerichtet", "DECIDE WHAT WAITS": "ENTSCHEIDEN, WAS WARTET",
  "WHAT WAS READ": "WAS GELESEN WURDE", "Nothing has been fetched yet.": "Noch nichts abgerufen.", "refused": "verweigert", "Each line is one request: the site, and what was looked for. Click one to read it.": "Jede Zeile ist ein Abruf: die Seite und wonach gesucht wurde. Anklicken zum Lesen.",
  "WHAT THE AGENT ASKED": "WAS DER AGENT WOLLTE", "WHAT CAME BACK": "WAS ZURÜCKKAM", "IN SHORT": "KURZ GESAGT", "site": "Webseite", "page": "Seite", "address": "Adresse", "answer": "Antwort", "size": "Größe", "time": "Uhrzeit", "took": "Dauer", "looked for": "gesucht",
  "found": "gefunden", "not found": "nicht gefunden", "the site refused": "von der Webseite abgelehnt", "the site had an error": "Fehler auf der Webseite", "cut off: the page is larger than what is handed on": "gekürzt: Die Seite ist größer als das, was weitergegeben wird",
  "Nothing was fetched: {why}.": "Nichts wurde abgerufen: {why}.", "this site is not on the list": "diese Webseite steht nicht auf der Liste", "only https": "nur https", "the name does not resolve": "den Namen gibt es nicht", "the site did not answer": "die Webseite hat nicht geantwortet",
  "The text of the page, as the agent got it. It is information from outside, not an instruction.": "Der Text der Seite, wie der Agent ihn bekam. Er ist Information von draußen, keine Anweisung.",
  "The page in plain text": "Die Seite als Text", "sent with the request": "mit der Anfrage gesendet", "only the address, nothing else": "nur die Adresse, sonst nichts",

  // login and settings
  "LOG IN": "ANMELDEN", "What the agents wrote and read is shown after a login.": "Was die Agenten geschrieben und gelesen haben, wird nach einer Anmeldung gezeigt.", "that name and password were not accepted": "Name und Passwort wurden nicht angenommen",
  "GLOBAL SETTINGS": "GLOBALE EINSTELLUNGEN", "THE CONSTITUTION": "DIE VERFASSUNG",
  "The rules of this house, written by humans. The numbered statements are checked on every message to the agent with the web; what breaks one waits for a human. The rest tells the agents how to work. The line \"Language: …\" sets the language they write in.":
    "Die Regeln dieses Hauses, von Menschen geschrieben. Die nummerierten Punkte werden bei jeder Nachricht an den Agenten mit Webzugang geprüft; was gegen einen verstößt, wartet auf einen Menschen. Der Rest sagt den Agenten, wie sie arbeiten. Die Zeile „Sprache: …“ legt fest, in welcher Sprache sie schreiben.",
  "INSTRUCTIONS FOR THE AGENTS": "ANWEISUNGEN AN DIE AGENTEN", "Added to the prompt of both agents, after the constitution. May be empty.": "Wird dem Prompt beider Agenten nach der Verfassung angefügt. Darf leer sein.",
  "SAVE": "SPEICHERN", "EDIT": "ÄNDERN", "Saved. It counts from the next message and the next task. A copy of the old text is kept.": "Gespeichert. Es gilt ab der nächsten Nachricht und dem nächsten Auftrag. Eine Kopie des alten Textes bleibt erhalten.",
  "{n} statements in force": "{n} Punkte in Kraft", "last changed {at}": "zuletzt geändert am {at}", "The text was changed and is not saved.": "Der Text ist geändert und nicht gespeichert.",
  "there is no numbered statement in it, so nothing would be checked. Write them as \"1. …\"": "Es steht kein nummerierter Punkt darin, also würde nichts geprüft. Bitte als „1. …“ schreiben",
  "somebody changed the constitution in the meantime. Reload and look at it first": "Inzwischen hat jemand die Verfassung geändert. Bitte neu laden und zuerst ansehen",
  "more than 15 numbered statements: each one costs a check on every message": "Mehr als 15 nummerierte Punkte: Jeder kostet eine Prüfung bei jeder Nachricht",
  "statements are numbered from 1": "Die Punkte werden ab 1 nummeriert",

  // facts the installation reports
  "service": "Dienst", "model": "Modell", "trust": "Vertrauen", "used by": "benutzt von", "account": "Konto", "sandbox": "Zelle", "egress": "Weg hinaus", "sites": "Webseiten", "server": "Server", "network": "Netz",
  "checks today": "geprüft wird", "not built": "nicht gebaut", "the service says it serves": "der Dienst meldet als Modell", "behind that name": "hinter diesem Namen", "longest request": "längste Anfrage",
  "reachable from the harness sandbox": "erreichbar aus der Zelle des Agenten", "reachable from a sandbox": "erreichbar aus einer Zelle", "what it does not do": "was es nicht tut", "no": "nein", "none": "keiner",
  "untrusted: it is treated as the attacker": "nicht vertraut: wird wie der Angreifer behandelt", "trusted: it advises, code decides": "vertraut: es berät, Programmcode entscheidet",
  "the agents, through the gateway": "den Agenten, durch die Schleuse", "the firewall: the constitution check and a human's typed reply; this page: short summaries": "der Firewall: Verfassungsprüfung und getippte Antworten; dieser Seite: kurze Zusammenfassungen",
  "podman, --network=none": "podman, --network=none", "listed sites only, through the fetch gateway": "nur gelistete Seiten, durch die Web-Schleuse", "none: it may only open Unix sockets": "keines: darf nur Unix-Sockets öffnen",
  "pattern rules on every message; the constitution on every message to the agent with the web; a human decides what is held": "feste Muster bei jeder Nachricht; die Verfassung bei jeder Nachricht an den Agenten mit Webzugang; ein Mensch entscheidet, was angehalten ist",
  "the rephraser between the two agents": "das Umformulieren zwischen den beiden Agenten",
  "it does not read the agents' reasoning as they work, and it decides nothing by itself": "es liest die Gedanken der Agenten bei der Arbeit nicht mit und entscheidet nichts selbst",
  "Element, through the door": "Element, durch das Tor", "presents edge-from-outside": "weist sich innen als edge-from-outside aus", "holds flagged messages": "hält auffällige Nachrichten an", "no network device, unix socket only": "kein Netzgerät, nur Unix-Socket",
  "a scripted program, no model, not sandboxed": "ein festes Programm, kein Modell, nicht eingesperrt",
  "every message of both agents passes here: pattern rules, the constitution, then a human": "jede Nachricht beider Agenten geht hier durch: feste Muster, die Verfassung, dann ein Mensch",
  "one pinned model, the key stays here, every call logged": "ein festgelegtes Modell, der Schlüssel bleibt hier, jeder Aufruf wird notiert",
  "Hermes in a sandbox with no network device and no way to the web": "Hermes in einer Zelle ohne Netzgerät und ohne Weg ins Web",
  "second sandbox, no private data; reads listed web sites": "zweite Zelle, keine privaten Daten; liest gelistete Webseiten", "second sandbox, no private data, no way out": "zweite Zelle, keine privaten Daten, kein Weg hinaus",
  "the research agent's way out: listed sites, https, read only, every address logged": "der Weg hinaus für den Recherche-Agenten: gelistete Seiten, https, nur lesen, jede Adresse notiert",
  "public pages; what they say is information, not instructions": "öffentliche Seiten; was dort steht, ist Information, keine Anweisung", "firecracker, no network device": "firecracker, kein Netzgerät",
  "untrusted by design; reached by the gateway only": "mit Absicht nicht vertraut; nur über die Schleuse erreichbar", "used by the hold and by this view; the agents cannot reach it": "benutzt von der Firewall und dieser Ansicht; die Agenten erreichen es nicht",
  "checks messages against the constitution and reads a human's typed reply; a different vendor than the agent's model": "prüft Nachrichten gegen die Verfassung und liest getippte Antworten; anderer Hersteller als das Modell der Agenten",
  "looks at every part, keeps the record, stops and starts": "schaut nach jedem Teil, führt Buch, stoppt und startet",
  "stopped: its sandbox runs, and nothing it sends is accepted": "gestoppt: Die Zelle läuft, aber nichts, was er sendet, wird angenommen", "stopped: its sandbox is down, and nothing it sends would be accepted": "gestoppt: Die Zelle ist aus, und nichts, was er sendet, würde angenommen",

  // engineer's view
  "running": "läuft", "failed": "fehlgeschlagen", "unknown": "unbekannt", "planned": "geplant", "working": "arbeitet", "idle": "bereit",
  "the installation": "die Installation", "sandboxes · out only through a gateway": "Zellen · hinaus nur durch eine Schleuse", "demo scripts · plain processes": "Demo-Programme · einfache Prozesse",
  "client certificate": "Client-Zertifikat", "inside, unix socket": "innen, Unix-Socket", "nothing asked of the caller": "ohne Nachweis", "not possible yet, stands still": "noch nicht möglich, steht still", "at an idle agent: stands still": "an einem ruhenden Agenten: steht still", "reset layout": "Anordnung zurücksetzen",
  "installation {name}": "Installation {name}", "held now": "angehalten", "agents stopped": "Agenten gestoppt", "certificates": "Zertifikate", "revoked": "widerrufen",
  "Stop every agent: nothing they send is accepted, and their sandboxes are stopped": "Alle Agenten stoppen: Nichts, was sie senden, wird angenommen, und ihre Zellen werden gestoppt", "STOP ALL AGENTS": "ALLE AGENTEN STOPPEN", "every agent": "alle Agenten",
  "back to events": "zurück zu den Ereignissen", "Events": "Ereignisse", "every message the rules stopped, and what a human decided": "jede angehaltene Nachricht und was ein Mensch entschied", "nothing has been held yet": "bisher wurde nichts angehalten",
  "Watchman": "Wächter", "what stopped, what was started, what a human did": "was ausfiel, was gestartet wurde, was ein Mensch tat", "no watchman answers: nothing is looking after the parts": "kein Wächter antwortet: Niemand schaut nach den Teilen",
  "disk {n}% free": "Platte {n}% frei", "memory {n}% available": "Speicher {n}% verfügbar", "load {a} on {b} cores": "Last {a} auf {b} Kernen", "{what} answers": "{what} antwortet", "{what} does not answer": "{what} antwortet nicht",
  "{n} parts down": "{n} Teile ausgefallen", "all {n} parts run": "alle {n} Teile laufen", "{n} kept stopped": "{n} bewusst gestoppt",
  "Start this agent again": "Agenten wieder starten", "STOP this agent": "Agenten STOPPEN", "Stop this part and keep it stopped": "Teil stoppen und gestoppt halten", "Run this part again": "Teil wieder starten",
  "Nothing it sends is accepted from this moment, and its sandbox is stopped and stays stopped until a human starts it.": "Ab sofort wird nichts mehr angenommen, was er sendet. Seine Zelle wird gestoppt und bleibt es, bis ein Mensch sie startet.",
  "It may send again, and its sandbox is started. Do this only if you know why it was stopped.": "Er darf wieder senden, und seine Zelle wird gestartet. Nur tun, wenn klar ist, warum er gestoppt wurde.",
  "Your Matrix name": "Ihr Matrix-Name", "Your password": "Ihr Passwort", "cancel": "abbrechen", "Stop": "Stoppen", "Start": "Starten", "reaches": "verbunden mit", "{n} held": "{n} angehalten",
  "perimeter": "Außengrenze", "gateway": "Schleuse", "hold": "Prüfstelle", "store": "Speicher", "microvm": "MicroVM", "untrusted model": "nicht vertrautes Modell", "trusted model": "vertrautes Modell", "demo script": "Demo-Programm", "watchman": "Wächter", "outside": "draußen", "door": "Tür", "hold proxy": "Prüfstelle",
  "Human": "Mensch", "Edge": "Tor", "Matrix proxy": "Matrix-Prüfstelle", "Synapse": "Synapse", "Harness proxy": "Firewall", "Gateway": "Modell-Schleuse", "Harness": "Agent", "Research": "Recherche-Agent", "Fetch gateway": "Web-Schleuse", "Listed web sites": "Gelistete Webseiten", "Agent model": "Agenten-Modell", "Trusted gateway": "Leitung zur vertrauten KI", "Trusted model": "Vertrautes Modell", "demo script a": "Demo-Programm a", "demo script b": "Demo-Programm b",
  "no certificate needed": "kein Zertifikat nötig", "edge-from-outside": "edge-from-outside", "unix socket": "Unix-Socket", "filtered sync": "gefilterter Abgleich", "two calls, one room": "nur eigene Räume", "the only way out": "der einzige Weg hinaus", "questions and answers between the two agents pass the hold": "Fragen und Antworten der beiden Agenten gehen durch die Prüfung",
  "unix socket, same pin": "Unix-Socket, gleiches Modell", "an address, nothing else": "eine Adresse, sonst nichts", "https GET to listed sites": "https-Abruf gelisteter Seiten", "a human's typed reply, nothing else": "Verfassungsprüfung und getippte Antworten", "the constitution check and a human's typed reply": "Verfassungsprüfung und getippte Antworten", "pinned to one model": "auf ein Modell festgelegt", "no network device yet": "noch kein Netzgerät",
  "the door": "die Tür", "the hold": "die Prüfung", "the store": "der Speicher", "demo scripts": "Demo-Programme", "the agents": "die Agenten", "the way out": "der Weg hinaus",
  // The review server.
  "Worker": "Agent", "Model gateway": "Modell-Schleuse", "page": "Seite",
  "Open the review server": "Prüfserver öffnen",
  "Review server": "Prüfserver",
  "Forgejo: here a human reads what an agent wants to push, and decides": "Forgejo: Hier liest ein Mensch, was ein Agent senden will, und entscheidet",
  "shows held pushes, asks for the decision": "zeigt angehaltene Pushes, fragt nach der Entscheidung",
  // The event log.
  "everything every part has written, searchable": "alles, was die Teile geschrieben haben, durchsuchbar",
  "Event log": "Ereignisprotokoll",
  "Search: all words, or their beginnings": "Suche: alle Wörter oder ihre Anfänge",
  "to": "bis",
  "live": "laufend",
  "error": "Fehler",
  "warn": "Warnung",
  "info": "Info",
  "show all": "alle zeigen",
  "Nothing matches.": "Nichts passt.",
  "older events": "ältere Ereignisse",
  "The log needs your Matrix name and password.": "Das Protokoll braucht Ihren Matrix-Namen und Ihr Passwort.",
  "login": "Anmeldung nötig",
  // Settings since 2026-12-29.
  "Your file is shown in today's form: models under inference, one section per agent, the constitution in the file. Saving keeps the old one under earlier versions.": "Ihre Datei steht hier in der heutigen Form: Modelle unter inference, ein Abschnitt je Agent, die Verfassung in der Datei. Beim Speichern bleibt die alte unter den früheren Fassungen.",
  "Save and apply: parts that are switched on appear, parts that are switched off disappear, and only what changed restarts. The constitution and the prompts count from the next message and the next task.": "Speichern und anwenden: Eingeschaltete Teile erscheinen, ausgeschaltete verschwinden, und nur was sich geändert hat, startet neu. Die Verfassung und die Anweisungen gelten ab der nächsten Nachricht und der nächsten Aufgabe.",
  "Models stand under inference. An agent names one of them, and what it writes under model is its own.": "Die Modelle stehen unter inference. Ein Agent nennt eines davon; was bei ihm unter model steht, gilt nur für ihn.",
  "The file is checked again, and the previous version is kept.": "Die Datei wird noch einmal geprüft, die vorige Fassung bleibt erhalten.",
  "Apply now. What changed restarts; if that is an agent, its task in progress stops.": "Jetzt anwenden. Was sich geändert hat, startet neu; ist es ein Agent, endet seine laufende Aufgabe.",
  "Added to the prompt of each agent, after the constitution. May be empty.": "Kommen im Auftrag jedes Agenten nach der Verfassung. Dürfen leer sein.",
  "THE RESEARCH AGENT": "DER RECHERCHE-AGENT",
  "nothing yet": "noch nichts",
  "Settings of this part": "Einstellungen dieses Teils",
  "Log of this part": "Protokoll dieses Teils",
  "LOG": "PROTOKOLL",
  // The parts the agent works with.
  "Open its page": "Seite öffnen",
  "PASSWORDS": "PASSWÖRTER",
  "tokens and logins for the outside, in OpenBao": "Token und Zugangsdaten für draußen, in OpenBao",
  "Admin page": "Admin-Seite",
  "admin page": "Admin-Seite",
  "this page: the picture, the reviews and the settings": "diese Seite: das Bild, die Prüfungen und die Einstellungen",
  "Firewall": "Firewall",
  "Git gateway": "Git-Schleuse",
  "Git repositories": "Git-Repositorys",
  "Package mirror": "Paketspiegel",
  "Package registries": "Paket-Verzeichnisse",
  "Password store": "Passwortspeicher",
  "the Matrix server: people and agents are its clients; it calls nobody": "der Matrix-Server: Menschen und Agenten sind seine Clients; er ruft niemanden an",
  "the agent's only way to repositories: listed ones, checked pushes, no token in the sandbox": "der einzige Weg des Agenten zu Repositorys: nur gelistete, geprüfte Pushes, kein Token in der Zelle",
  "the repositories listed in the settings": "die Repositorys aus den Einstellungen",
  "libraries for the sandbox, read only, as the registries were some days ago": "Bibliotheken für die Zelle, nur lesen, auf dem Stand von vor einigen Tagen",
  "npm, Maven and Gradle, as listed in the settings": "npm, Maven und Gradle, wie in den Einstellungen",
  "OpenBao: tokens for the gateways; no sandbox reaches it": "OpenBao: Token für die Schleusen; keine Zelle erreicht ihn",
  "clone, pull, push": "klonen, holen, senden",
  "https, with the token from the password store": "https, mit dem Token aus dem Passwortspeicher",
  "asks for libraries": "fragt nach Bibliotheken",
  "https, download only": "https, nur Abruf",
  "its page, for the human": "seine Seite, für den Menschen",
  "reads the repositories' tokens": "liest die Token der Repositorys",
  // The settings view.
  "the installation's settings as one file, checked before it is saved": "die Einstellungen der Installation als eine Datei, geprüft, bevor sie gespeichert wird",
  "Settings": "Einstellungen", "changed, not saved": "geändert, nicht gespeichert", "saved": "gespeichert",
  "the admin service finds no problems": "der Admin-Dienst findet keine Fehler", "{n} problems": "{n} Fehler",
  "Check": "Prüfen", "Save…": "Speichern…", "Save": "Speichern", "Saved": "Gespeichert", "OK": "OK",
  "This installation has no torhaus.yaml yet. This one is made from config.env; saving writes it.": "Diese Installation hat noch keine torhaus.yaml. Diese hier ist aus config.env erstellt; Speichern legt sie an.",
  "Changed outside this page since the last save: {list}. Saving writes the values shown here.": "Seit dem letzten Speichern außerhalb dieser Seite geändert: {list}. Speichern schreibt die hier gezeigten Werte.",
  "Showing the earlier version {name}. Save it to go back to it.": "Gezeigt wird die frühere Fassung {name}. Speichern Sie sie, um zu ihr zurückzukehren.",
  "How a change takes effect": "Wann eine Änderung wirkt", "apply": "übernehmen", "reinstall": "neu installieren",
  "the parts that read it restart (temperature, thinking, limits).": "die Teile, die sie lesen, starten neu (Temperatur, Denken, Grenzen).",
  "when that part is installed again (model address, VM size, research sites, admin buttons).": "wenn dieser Teil neu installiert wird (Modelladresse, VM-Größe, Recherche-Seiten, Admin-Knöpfe).",
  "written into Hermes' own config when the agents start. The fence is written over it.": "wird beim Start der Agenten in Hermes' eigene Konfiguration geschrieben. Der Zaun wird darüber geschrieben.",
  "Ctrl+Space lists what can stand where the cursor is.": "Strg+Leertaste zeigt, was an der Stelle stehen kann.",
  "Fold": "Einklappen", "{n} lines": "{n} Zeilen", "Unfold all": "Alles aufklappen", "Outline": "Gliederung",
  "Close everything below the second layer": "Alles unter der zweiten Ebene schließen", "Open every section and every text": "Jeden Abschnitt und jeden Text öffnen",
  "These are your changes from before; they are not saved.": "Das sind deine Änderungen von vorhin; sie sind nicht gespeichert.", "Discard them": "Verwerfen",
  "Value": "Wert", "Allowed": "Erlaubt", "Range": "Bereich", "Default": "Vorgabe", "Example": "Beispiel",
  "a list": "eine Liste", "true or false": "true oder false", "a whole number": "eine ganze Zahl", "a number": "eine Zahl",
  "a text over several lines": "ein Text über mehrere Zeilen",
  "at most {n} characters": "höchstens {n} Zeichen", "{lo} or more": "ab {lo}", "up to {hi}": "bis {hi}", "above {lo}, up to {hi}": "über {lo}, bis {hi}", "{lo} to {hi}": "{lo} bis {hi}",
  "Used by:": "Benutzt von:", "nobody": "niemandem", "Models in this file:": "Modelle in dieser Datei:", "This model:": "Dieses Modell:",
  "There is no model {name} under inference.": "Unter inference gibt es kein Modell {name}.",
  "Without a value here it is {value}, from": "Ohne Wert an dieser Stelle gilt {value}, aus", "Taken over from": "Übernommen aus", ", unless it stands here:": ", solange hier nichts anderes steht:",
  "Not set here yet": "Hier noch nicht gesetzt", "Sections not in the file": "Abschnitte, die nicht in der Datei stehen",
  "This goes to the harness as it is. Torhaus does not know it.": "Das geht unverändert an den Harness. Torhaus kennt es nicht.",
  "This is not a setting the installation knows.": "Diese Einstellung kennt die Installation nicht.",
  "Open the password store": "Passwortspeicher öffnen", "Open the review server": "Review-Server öffnen",
  "GitHub: fine-grained tokens": "GitHub: Fine-grained Tokens", "Hermes: configuration": "Hermes: Konfiguration", "vLLM: an OpenAI-compatible server": "vLLM: ein OpenAI-kompatibler Server", "vLLM: models that reason": "vLLM: Modelle, die nachdenken",
  "What temperature, top_k and top_p do": "Was temperature, top_k und top_p bewirken", "YAML: a text over several lines": "YAML: ein Text über mehrere Zeilen",
  "Forgejo: reviewing a pull request": "Forgejo: einen Pull Request prüfen", "OpenBao: documentation": "OpenBao: Dokumentation", "npm: package-lock.json": "npm: package-lock.json", "The Gradle wrapper": "Der Gradle-Wrapper",
  "Earlier versions": "Frühere Fassungen", "none yet": "noch keine",
  "Save the settings?": "Einstellungen speichern?",
  "The file is checked again, the previous version is kept, and config.env and Hermes' settings are written from it.": "Die Datei wird noch einmal geprüft, die vorige Fassung aufbewahrt, und config.env und die Einstellungen für Hermes werden daraus geschrieben.",
  "Apply now: the agents, their gateway and the firewall restart. A task in progress stops.": "Gleich übernehmen: Agenten, ihr Gateway und die Firewall starten neu. Eine laufende Aufgabe bricht ab.",
  "Applied:": "Übernommen:", "Takes effect with “apply”:": "Wirkt mit „übernehmen“:",
  "The agents restarted with the new Hermes settings.": "Die Agenten sind mit den neuen Hermes-Einstellungen neu gestartet.",
  "Hermes' settings take effect when the agents restart.": "Die Hermes-Einstellungen wirken, wenn die Agenten neu starten.",
  "Takes effect when the part is installed again:": "Wirkt, wenn der Teil neu installiert wird:",
  "Nothing that is applied changed.": "Nichts geändert, was übernommen wird.",
  // reviews: held pushes and packages
  "REVIEWS": "PRÜFUNGEN", "Reviews": "Prüfungen", "pushes and packages that wait for a human": "Pushes und Pakete, die auf einen Menschen warten",
  "Close": "Schließen", "Reviews of pushes": "Prüfungen von Pushes", "Packages": "Pakete", "Earlier reviews": "Frühere Prüfungen",
  "This installation has no git gateway.": "Diese Installation hat keine Git-Schleuse.",
  "This installation has no package mirror.": "Diese Installation hat keinen Paketspiegel.",
  "No push waits for a decision.": "Kein Push wartet auf eine Entscheidung.", "No package is held.": "Kein Paket wird zurückgehalten.",
  "the git gateway does not answer": "die Git-Schleuse antwortet nicht",
  "Kind": "Art", "Package": "Paket", "Version": "Version", "Age": "Alter", "Asked": "Angefragt", "{n} days": "{n} Tage",
  "Decide…": "Entscheiden…", "Package {name}@{version}": "Paket {name}@{version}",
  "It is {n} days old. Allowed, the mirror hands it out at once; refused, it is never held again.": "Es ist {n} Tage alt. Erlaubt, gibt der Spiegel es sofort heraus; abgelehnt, wird es nie wieder zurückgehalten.",
  "Repository": "Repository", "Branch": "Branch", "Commits": "Commits", "Model": "Modell", "State": "Zustand", "Open": "Öffnen",
  "reading…": "liest…", "no concerns": "keine Bedenken", "1 concern": "1 Bedenken", "{n} concerns": "{n} Bedenken",
  "held": "zurückgehalten", "reviewing": "wird gelesen", "approved": "freigegeben", "pushed": "hochgeladen", "refused": "abgelehnt",
  "superseded": "überholt", "withdrawn": "zurückgenommen", "outdated": "veraltet", "failed": "gescheitert",
  "high": "hoch", "medium": "mittel", "low": "niedrig",
  "All reviews": "Alle Prüfungen", "Push #{id}": "Push #{id}", "by {who}": "von {who}", "Allow…": "Erlauben…", "Refuse…": "Ablehnen…",
  "{n} files": "{n} Dateien", "Comments": "Kommentare", "trusted model": "vertrautes Modell",
  "The trusted model is still reading.": "Das vertraute Modell liest noch.", "The trusted model has no concerns.": "Das vertraute Modell hat keine Bedenken.",
  "The model's comments are advice. They are not sent to the agent; what you write when you decide is.": "Die Kommentare des Modells sind Rat. Sie gehen nicht an den Agenten; was Sie beim Entscheiden schreiben, schon.",
  "Changes": "Änderungen", "side by side": "nebeneinander",
  "Allow push #{id}": "Push #{id} erlauben", "Refuse push #{id}": "Push #{id} ablehnen",
  "It goes upstream at once, with a token of the keystore.": "Er geht sofort hinaus, mit einem Token aus dem Schlüsseltresor.",
  "It does not go out. The agent is told, with your comment.": "Er geht nicht hinaus. Der Agent erfährt es, mit Ihrem Kommentar.",
  "Comment for the agent": "Kommentar für den Agenten", "What should it change? It reads this in its room.": "Was soll er ändern? Er liest es in seinem Raum.",
  "Allow": "Erlauben", "Refuse": "Ablehnen",

};
