package engine

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/html"
)

// news_watch.go — which items a patch note or dev blog touches, and which way
// the change points.
//
// This reads wording, not game mechanics. "Damage increased from 5 to 7" on an
// item is a fact; "so demand will rise" is a guess, and everything built on it
// has to say so. Each hit therefore carries the sentence it came from, and
// nothing here is ever a buy recommendation.

// News effects, from the point of view of someone holding or building the item.
const (
	NewsStronger = "stronger"
	NewsWeaker   = "weaker"
	NewsChanged  = "changed" // direction unclear, or pulls both ways
	NewsSupply   = "supply"  // how it is made or where it comes from
	NewsNew      = "new"
)

// NewsPost is one article, with its body as HTML.
type NewsPost struct {
	ID        string
	Title     string
	Link      string
	Kind      string // news | dev-blogs | patch-notes
	Published time.Time
	HTML      string
}

// NewsName is one item name to look for.
type NewsName struct {
	TypeID int32
	Name   string
}

// NewsLine is one sentence or bullet with what it sits under.
type NewsLine struct {
	Text    string
	Parents []string // enclosing bullets, nearest first
	Heading string   // nearest heading
	Section string   // the wider heading above it
	Date    time.Time
}

// NewsHit is one item mentioned by one article.
type NewsHit struct {
	TypeID   int32     `json:"type_id"` // 0 for something not in the item data yet
	Name     string    `json:"name"`
	Effect   string    `json:"effect"`
	Quotes   []string  `json:"quotes"`
	Date     time.Time `json:"date"`
	Upcoming bool      `json:"upcoming"` // announced, not known to be live
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Link     string    `json:"link"`
}

const newsMaxQuotes = 4

var (
	newsBlocks    = map[string]bool{"p": true, "li": true, "h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "td": true, "th": true, "tr": true, "div": true, "br": true, "ul": true, "ol": true, "table": true, "blockquote": true}
	newsHeadings  = map[string]int{"h1": 1, "h2": 2, "h3": 3, "h4": 4, "h5": 5, "h6": 6}
	newsDate      = regexp.MustCompile(`\b(20\d\d)-(\d\d)-(\d\d)\b`)
	newsFromTo    = regexp.MustCompile(`(?i)from\s+([\d.,]+)\s*%?\s*\S{0,6}\s+to\s+([\d.,]+)`)
	newsToFrom    = regexp.MustCompile(`(?i)([\d.,]+)\s*%?\s*[\w/]{0,6}\s*\((?:from|was|previously)\s+([\d.,]+)`)
	newsUp        = regexp.MustCompile(`(?i)\b(increas\w*|improv\w*|rais\w*|higher|buff\w*|added|gains?|new bonus|faster|more)\b`)
	newsDown      = regexp.MustCompile(`(?i)\b(reduc\w*|decreas\w*|lower\w*|nerf\w*|removed?|slower|less|no longer)\b`)
	newsReduction = regexp.MustCompile(`(?i)\b(reduction|bonus)\b`)
	// Stats where a smaller number helps the pilot.
	newsLowerBetter = regexp.MustCompile(`(?i)\b(mass|cpu (usage|need|requirement)|power ?grid (usage|need|requirement)|fitting (cost|requirement)s?|activation cost|capacitor (need|usage|cost)|signature radius|duration|cycle time|cool ?down|reload|reactivation delay|align time|recharge time|scan resolution penalty|penalty|drawback|inertia|explosion radius|rate of fire time|required skill)\b`)
	newsSupplyWords = regexp.MustCompile(`(?i)\b(blueprints?|manufactur\w*|build (cost|time|requirement)s?|material (cost|requirement)s?|reactions?|reaction time|formulas?|reprocess\w*|refin\w*|yield|drop(s| rate| chance)?|loot|spawn\w*|asteroids?|moon (ore|goo|material)s?|invention|required materials?|LP stores?|seeded)\b`)
	newsNewWords    = regexp.MustCompile(`(?i)\b(new|introduc\w+|brand[- ]new|coming to|arriv\w+)\b`)
	newsThings      = regexp.MustCompile(`(?i)\b(ships?|hulls?|modules?|frigates?|destroyers?|cruisers?|battlecruisers?|battleships?|dreadnoughts?|carriers?|freighters?|industrials?|drones?|ammunition|ammo|charges?|rigs?|structures?|deployables?|blueprints?|implants?|boosters?|materials?)\b`)
	newsHullName    = regexp.MustCompile(`\b([A-Z][\w'-]+(?: [A-Z][\w'-]+)* (?:Navy|Fleet|Imperial|Federation|Republic|Tribal|State|Police) Issue)\b`)
	newsSkip        = regexp.MustCompile(`(?i)(defect|bug ?fix|graphics|audio|sound|user interface|\bui\b|locali[sz]ation|translation|known issue|skins?\b|personali[sz]ation|new player|tutorial|launcher|client|technical)`)
	newsFixLine     = regexp.MustCompile(`(?i)^(fixed|corrected|resolved|addressed)\b`)
)

// ParseNewsHTML breaks an article into lines that remember their headings and
// enclosing bullets, because a bullet reading "Damage increased to 7" only
// means something next to the item it hangs under.
func ParseNewsHTML(src string, published time.Time) []NewsLine {
	root, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return nil
	}
	var out []NewsLine
	heads := [7]string{}
	date := published
	context := func(parents []string) NewsLine {
		l := NewsLine{Parents: append([]string(nil), parents...), Date: date}
		for lvl := 6; lvl >= 1; lvl-- {
			if heads[lvl] == "" {
				continue
			}
			if l.Heading == "" {
				l.Heading = heads[lvl]
			} else {
				l.Section = heads[lvl] + " / " + l.Section
			}
		}
		return l
	}
	emit := func(text string, parents []string) {
		if text = strings.Join(strings.Fields(text), " "); text == "" {
			return
		}
		l := context(parents)
		l.Text = text
		out = append(out, l)
	}
	// own is a node's text without nested blocks.
	var own func(n *html.Node) string
	own = func(n *html.Node) string {
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type == html.ElementNode && c.Data != "ul" && c.Data != "ol" && c.Data != "table" && c.Data != "script" && c.Data != "style":
				b.WriteString(own(c))
				if newsBlocks[c.Data] {
					b.WriteString(" ")
				}
			}
		}
		return b.String()
	}
	var walk func(n *html.Node, parents []string)
	walk = func(n *html.Node, parents []string) {
		if n.Type == html.ElementNode {
			switch {
			case n.Data == "script" || n.Data == "style":
				return
			case newsHeadings[n.Data] > 0:
				lvl := newsHeadings[n.Data]
				text := strings.Join(strings.Fields(own(n)), " ")
				for i := lvl; i <= 6; i++ {
					heads[i] = ""
				}
				if d, ok := parseNewsDate(text); ok {
					date = d
				}
				l := context(nil)
				l.Text = text
				if text != "" {
					out = append(out, l)
				}
				heads[lvl] = text
				return
			case n.Data == "li":
				text := strings.Join(strings.Fields(own(n)), " ")
				emit(text, parents)
				inner := parents
				if text != "" {
					inner = append([]string{text}, parents...)
				}
				var nested func(m *html.Node)
				nested = func(m *html.Node) {
					for c := m.FirstChild; c != nil; c = c.NextSibling {
						if c.Type != html.ElementNode {
							continue
						}
						if c.Data == "ul" || c.Data == "ol" || c.Data == "table" {
							walk(c, inner)
						} else {
							nested(c)
						}
					}
				}
				nested(n)
				return
			case n.Data == "tr":
				emit(own(n), parents)
				return
			case n.Data == "p":
				text := strings.Join(strings.Fields(own(n)), " ")
				if d, ok := parseNewsDate(text); ok && len(text) < 60 && !strings.Contains(strings.ToLower(text), "update") {
					date = d
				}
				emit(text, parents)
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, parents)
		}
	}
	walk(root, nil)
	return out
}

func parseNewsDate(s string) (time.Time, bool) {
	m := newsDate.FindString(s)
	if m == "" {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", m)
	return t, err == nil
}

// newsIndex finds item names in prose, longest name first.
type newsIndex struct {
	byName  map[string]NewsName
	longest int
}

func newNewsIndex(names []NewsName) newsIndex {
	idx := newsIndex{byName: make(map[string]NewsName, len(names))}
	for _, n := range names {
		words := newsWords(n.Name)
		if len(words) == 0 {
			continue
		}
		idx.byName[strings.ToLower(strings.Join(words, " "))] = n
		idx.longest = max(idx.longest, len(words))
	}
	return idx
}

func newsWords(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-')
	})
}

func (idx newsIndex) find(text string) []NewsName {
	words := newsWords(strings.ReplaceAll(text, "’", "'"))
	var out []NewsName
	for i := 0; i < len(words); {
		step := 1
		for n := min(idx.longest, len(words)-i); n >= 1; n-- {
			hit, ok := idx.byName[strings.ToLower(strings.Join(words[i:i+n], " "))]
			if !ok {
				continue
			}
			// One-word names are often ordinary words. Take them only where
			// they are written as a name: capitalised, and not merely because
			// they open the sentence.
			if n == 1 && (words[i] != hit.Name || (i == 0 && len(words) > 3)) {
				continue
			}
			out = append(out, hit)
			step = n
			break
		}
		i += step
	}
	return out
}

// NewsDirection reads which way a sentence moves a stat: 1 better for the
// pilot flying it, -1 worse, 0 unclear.
func NewsDirection(s string) int {
	dir := 0
	if m := newsFromTo.FindStringSubmatch(s); m != nil {
		dir = compareNewsNumbers(m[1], m[2])
	} else if m := newsToFrom.FindStringSubmatch(s); m != nil {
		dir = compareNewsNumbers(m[2], m[1])
	}
	if dir == 0 {
		up, down := newsUp.MatchString(s), newsDown.MatchString(s)
		if up != down {
			dir = 1
			if down {
				dir = -1
			}
		}
	}
	// "5% bonus to rate of fire increased" and "reduction in penalty
	// increased" are bonuses growing, whatever the stat.
	if dir != 0 && newsLowerBetter.MatchString(s) && !newsReduction.MatchString(s) {
		dir = -dir
	}
	return dir
}

func compareNewsNumbers(from, to string) int {
	parse := func(s string) (float64, bool) {
		v, err := strconv.ParseFloat(strings.Trim(strings.ReplaceAll(s, ",", ""), "."), 64)
		return v, err == nil
	}
	a, okA := parse(from)
	b, okB := parse(to)
	switch {
	case !okA || !okB || a == b:
		return 0
	case b > a:
		return 1
	default:
		return -1
	}
}

// ScanNews finds the items each post touches since the given time. One hit per
// item, post and effective date, with the sentences behind it.
func ScanNews(posts []NewsPost, names []NewsName, since, now time.Time) []NewsHit {
	idx := newNewsIndex(names)
	type key struct {
		post, name string
		day        string
	}
	type acc struct {
		hit      NewsHit
		up, down int
		supply   int
		isNew    bool
	}
	found := map[key]*acc{}
	var order []key

	for _, p := range posts {
		for _, l := range ParseNewsHTML(p.HTML, p.Published) {
			if l.Date.Before(since) || newsFixLine.MatchString(l.Text) ||
				newsSkip.MatchString(l.Heading) || newsSkip.MatchString(l.Section) {
				continue
			}
			// The nearest place that names an item is what the line is about.
			var items []NewsName
			for _, text := range append(append([]string{l.Text}, l.Parents...), l.Heading) {
				if items = idx.find(text); len(items) > 0 {
					break
				}
			}
			unknown := false
			if len(items) == 0 {
				for _, text := range append(append([]string{l.Text}, l.Parents...), l.Heading) {
					if m := newsHullName.FindString(text); m != "" {
						items, unknown = []NewsName{{Name: m}}, true
						break
					}
				}
			}
			quote := l.Text
			dir, supply := NewsDirection(l.Text), newsSupplyWords.MatchString(l.Text)
			if dir == 0 && len(l.Parents) > 0 && len(idx.find(l.Text)) > 0 {
				// "These modules do more damage:" followed by a plain list.
				up := l.Parents[0]
				dir = NewsDirection(up)
				supply = supply || newsSupplyWords.MatchString(up)
				if dir != 0 || supply {
					quote = strings.TrimSuffix(up, ":") + ": " + l.Text
				}
			}
			fresh := newsNewWords.MatchString(l.Text) && newsThings.MatchString(l.Text)
			if len(items) == 0 {
				// A new thing with no name we know: worth reading, once.
				if !fresh || len(l.Text) > 400 {
					continue
				}
				items, unknown = []NewsName{{Name: p.Title}}, true
			} else if dir == 0 && !supply && !fresh && !unknown {
				continue // named in passing
			}
			for _, it := range items {
				k := key{p.ID + p.Link, strings.ToLower(it.Name), l.Date.Format("2006-01-02")}
				a := found[k]
				if a == nil {
					a = &acc{hit: NewsHit{
						TypeID: it.TypeID, Name: it.Name, Quotes: []string{}, Date: l.Date,
						Kind: p.Kind, Title: p.Title, Link: p.Link,
						Upcoming: p.Kind != "patch-notes" || l.Date.After(now),
					}}
					found[k] = a
					order = append(order, k)
				}
				if len(a.hit.Quotes) < newsMaxQuotes && !containsString(a.hit.Quotes, clipNews(quote)) {
					a.hit.Quotes = append(a.hit.Quotes, clipNews(quote))
				}
				a.isNew = a.isNew || unknown
				switch {
				case supply:
					a.supply++
				case dir > 0:
					a.up++
				case dir < 0:
					a.down++
				}
			}
		}
	}

	out := make([]NewsHit, 0, len(order))
	for _, k := range order {
		a := found[k]
		switch {
		case a.isNew:
			a.hit.Effect = NewsNew
		case a.up > 0 && a.down == 0:
			a.hit.Effect = NewsStronger
		case a.down > 0 && a.up == 0:
			a.hit.Effect = NewsWeaker
		case a.up == 0 && a.down == 0 && a.supply > 0:
			a.hit.Effect = NewsSupply
		default:
			a.hit.Effect = NewsChanged
		}
		out = append(out, a.hit)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Upcoming != out[j].Upcoming {
			return out[i].Upcoming
		}
		return out[i].Date.After(out[j].Date)
	})
	return out
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func clipNews(s string) string {
	r := []rune(s)
	if len(r) <= 240 {
		return s
	}
	return strings.TrimSpace(string(r[:239])) + "…"
}
