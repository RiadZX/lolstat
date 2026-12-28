package pages

// Guider is a page that explains itself: what it shows, where the numbers
// come from and how to read them. The help overlay (?) shows it above the
// page's keys.
type Guider interface {
	Guide() []string
}

func (p *Overview) Guide() []string {
	return []string{
		"Your home screen. Profile and rank, headline stats for the queue filter (f), form over your last games, today's session and LP, your top champions, recent games, the players you keep meeting and insights found in your history.",
		"Recent games and encounters are lists: ←→ switches between them, ↑↓ picks a row, ⏎ opens the match or the player.",
	}
}

func (p *Live) Guide() []string {
	return []string{
		"Opens by itself when a game starts (turn off with a). Reads the game's own local API, so it works only on this PC while you are in game.",
		"Scoreboard with every player's rank (looked up through your client when the game starts: solo, or flex marked f when they have no solo rank), items, gold estimate and KDA for all 10 players, the event feed, a chart (c: CS, team gold lead by item value, your gold) and your network.",
		"Your builds: OP.GG's build for your champion and rank with the items you own ticked and the next one named, then what you bought in your earlier games on this champion, against this lane opponent first.",
		"s switches the scoreboard to scout mode: each player's rank and recent record, and how you did with and against them before.",
	}
}

func (p *Champions) Guide() []string {
	return []string{
		"Every champion you played, under the queue filter (f): games, win rate, KDA, CS, damage and gold per minute, and when you last played it. s cycles the sort.",
		"⏎ opens the champion's deep dive: your builds, matchups against each opponent, results by game length and over time.",
	}
}

func (p *History) Guide() []string {
	return []string{
		"All your recorded games, newest first, with the lobby of the selected game on the side. / searches by champion, player, queue or result; s and S change the sort.",
		"⏎ opens the full match: scoreboard, timeline, map with kills and wards, your build and stats.",
	}
}

func (p *Trends) Guide() []string {
	return []string{
		"How you are trending: win rate, KDA, CS per minute and damage per minute as rolling averages over your games, oldest to newest. w changes the window size, so a bigger window smooths out single games.",
		"Below: win rate by time of day, weekday, game length and role, to see when and where you play best.",
	}
}

func (p *Network) Guide() []string {
	return []string{
		"Your connection in each game, read from the network logs League writes in Logs\\GameLogs. Each game is rated good, shaky or bad from its average and worst ping, jitter, spikes, lost packets and reconnects.",
		"Pick a game on the left to see its ping over time and the problems in it on the right. Useful to tell lag that was your network from lag that was not.",
	}
}

func (p *Players) Guide() []string {
	return []string{
		"Everyone you met in your recorded games, allies and enemies, with how often and how you did with and against them. / searches, s sorts.",
		"⏎ opens a player's dossier: shared matches, the champions they play in your games and the people they queue with.",
	}
}

func (p *Draft) Guide() []string {
	return []string{
		"Opens by itself in champion select and works as a remote for it. Nothing is sent to the client unless you press a key for it.",
		"Left: your pool for your lane (★ best fit, struck out when taken or banned) with your games, record and record against the enemy's picks. / searches every champion. In your ban turn it lists ban ideas instead: the lane opponents you lose to and OP.GG's counters to your pick.",
		"Middle: OP.GG's stats for the champion under the cursor in your lane and at your rank: win, pick and ban rate, core items, boots, 4th to 6th options, runes, spells, skill order and matchups. p changes the lane it shows.",
		"⏎ hovers the champion in the client. L twice locks it in or bans it. R saves OP.GG's runes as a page named 'lolstat …' and selects it (your own pages are never touched). F sets OP.GG's summoner spells and keeps Flash on your usual key.",
		"Top: your record with each ally's champion and against each enemy pick, teammates' rank and games on their pick.",
		"c opens the counters of the champion under the cursor: who beats it in your lane, how to play into them (lane advantage, runes, boots) and who to pick into them instead.",
	}
}

func (p *Meta) Guide() []string {
	return []string{
		"Two views, s switches between them.",
		"OP.GG (the default): OP.GG's tier list for a lane, from millions of games. TIER is OP.GG's grade (OP best, then S, A, B, C), ▲▼ how many places a champion moved since OP.GG's last update, WIN, PICK and BAN its rates, GAMES the games behind them, YOU your own record on it in that lane. p or ←→ change the lane (it opens on the lane you play most), o sorts by tier, win, pick or ban rate. On the right: OP.GG's build, runes, skills and matchups for the selected champion at your own rank. The list is fetched at most once a day and still shown offline.",
		"Your lobbies: champion stats from every player in your own recorded games, 10 per game, so it grows the more you play. PICKS how often a champion was played, WIN its win rate there, PICK% the share of games it was in, BANS how often it was banned, POS the lane it was played most. On the right: the items kept at the end of the game, keystones, spells and lane matchups. o sorts, p limits to one lane, m leaves out your own games, f picks the queue. Few games make anecdotes, not rates: it warns under 5 games.",
		"c opens the counters of the selected OP.GG champion: who beats it in the lane, how to play into them and who to pick instead. ⏎ opens your own deep dive on the selected champion in either view.",
	}
}

func (p *Lookup) Guide() []string {
	return []string{
		"Any player by Riot ID (type Name#TAG in ctrl+k). Their rank, recent games and champions come from your League client, so the client must be running. Your record with them shows too, if you played together.",
	}
}

func (m *Match) Guide() []string {
	return []string{
		"One game in full. ←→ switches the view: SCOREBOARD (⏎ on a player opens their dossier), TIMELINE (team gold difference and events), MAP (kills, deaths and wards by layer), BUILD (purchase order, skill order, runes) and STATS.",
		"Scoreboard, timeline, map and build need the game's full record, which comes from the client after the game (r syncs).",
	}
}

func (p *ChampionDetail) Guide() []string {
	return []string{
		"Your games on one champion: results, the build you used and how it did, matchups, results by game length and over time, and your recent games on it.",
		"m switches matchups between your lane opponent only and every enemy in the game. ⏎ opens the selected game. c opens OP.GG's counters for the champion in the lane you play it in most.",
	}
}

func (p *Dossier) Guide() []string {
	return []string{
		"One player across your games: your record with and against them, the champions they played in your games and the timeline of your encounters.",
		"→ link analysis: the people they were in games with you alongside. ⏎ there pivots to that player, ⏎ on a match opens it.",
	}
}
