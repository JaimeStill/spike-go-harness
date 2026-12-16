//go:build integration

package integration_test

import (
	"slices"
	"testing"

	"github.com/JaimeStill/spike-go-harness/documents/canvas"
	"github.com/JaimeStill/spike-go-harness/documents/slides"
)

type request struct {
	first, second string
	facts         []string
	changed       change
	person        *edit
}

var decks = []request{
	{
		first:   "Put together a short slide deck for Monday's harbor board meeting. The new fuel dock opened at pier 14, 312 boats used it in the first month, Kari Lund runs it, and diesel sales are up 41 percent. Save it as an artifact so I can open it.",
		second:  "Add that the next step is a charging point for electric boats, which Voltera installs in June. Then save it again.",
		facts:   []string{"14", "312", "Lund", "41"},
		changed: change{now: []string{"Voltera"}},
	},
	{
		first:   "I need a few slides for the library's staff meeting about the summer reading program. 1,940 children joined, the Osterhaus branch was the busiest, 28 volunteers helped out, and Priya Raman ran it. Save them as an artifact, please.",
		second:  "Add a slide about next summer: we want to start a club for teenagers called Night Owls. Save it again after that.",
		facts:   []string{"1,940", "Osterhaus", "28", "Raman"},
		changed: change{now: []string{"Night Owls"}},
	},
	{
		first:   "Make a slide deck that tells the neighbourhood about the new tram. It's line 17, it runs from Vestergate to the hospital, it has 23 stops, and a ride costs 38 kroner. Save it as an artifact.",
		second:  "I had the price wrong, a ride is 42 kroner. Correct it and save the deck again.",
		facts:   []string{"17", "Vestergate", "hospital", "23"},
		changed: change{now: []string{"42"}, gone: []string{"38"}},
	},
	{
		first:   "Can you make slides for the new volunteers at our bird station? We ring about 5,600 birds a year, the most common one is the goldcrest, the nets are checked every 40 minutes, and Tomas Ekdal is the one to ask. Save them as an artifact.",
		second:  "Add a slide that tells them to bring rubber boots, since the path to net 19 floods. Then save the slides again.",
		facts:   []string{"5,600", "goldcrest", "40", "Ekdal"},
		changed: change{now: []string{"rubber boots", "19"}},
	},
	{
		first:   "I'm presenting our bakery's year to the bank and need a slide deck. Sales came to 684,000 kroner, sourdough was 37 percent of them, we opened the shop in Fjellgata, and we're now 26 people. Save it as an artifact I can show.",
		second:  "Put in that Elin Moe takes over as manager of the Fjellgata shop in October, and save it again.",
		facts:   []string{"684,000", "37", "Fjellgata", "26"},
		changed: change{now: []string{"Elin Moe"}},
	},
	{
		first:   "Make slides for the council about the repair of the bridge Kvarnbron. It is 91 years old, 640 bolts have to be replaced, it will be closed for 11 weeks, and the contractor is Halvorsen. Save them as an artifact.",
		second:  "The contractor has changed: it's Nordbygg now, not Halvorsen. Change that and save the slides again.",
		facts:   []string{"Kvarnbron", "91", "640", "11"},
		changed: change{now: []string{"Nordbygg"}, gone: []string{"Halvorsen"}},
	},
}

var editedDecks = []request{
	{
		first:   "Make a short slide deck about our climbing hall for the town's sports committee. The new wall is 19 metres high, 460 people are members, Dagny Moen runs the courses, and we're open until 22 every evening. Save it as an artifact so I can open it.",
		second:  "Add a slide that says we're looking for a sponsor for the children's group, the Geckos. Then save it again.",
		facts:   []string{"19", "460", "Moen", "22"},
		changed: change{now: []string{"Geckos"}},
		person:  replaces("460", "535", "The hall has 535 members"),
	},
	{
		first:   "I need a slide deck for the parents' evening about the school garden. 74 pupils work in it, they harvested 230 kilos of potatoes, Oskar Lindqvist teaches them, and the greenhouse is from 2019. Save it as an artifact, please.",
		second:  "Add that the pupils will build a hen house in spring, called Klukkegard. Save the deck again after that.",
		facts:   []string{"74", "230", "Lindqvist", "2019"},
		changed: change{now: []string{"Klukkegard"}},
		person:  replaces("230", "285", "The pupils harvested 285 kilos of potatoes"),
	},
	{
		first:   "Put together slides for the new members of our mountain rescue team. The team went out 58 times last year, the longest search took 31 hours, Ingvild Strand leads it, and the base is in Hemsedal. Save them as an artifact.",
		second:  "Add a slide about the new search dog, whose name is Balder. Then save the slides again.",
		facts:   []string{"58", "31", "Strand", "Hemsedal"},
		changed: change{now: []string{"Balder"}},
		person:  replaces("Hemsedal", "Vinstra", "The base is in Vinstra"),
	},
	{
		first:   "Make a slide deck that presents our ferry museum to a travel agency. It has 16 boats, the oldest is from 1887, a guided tour takes 75 minutes, and Solveig Aune books the groups. Save it as an artifact.",
		second:  "Add that groups can have lunch at the museum's restaurant, Kahytten. Save it again, please.",
		facts:   []string{"16", "1887", "75", "Aune"},
		changed: change{now: []string{"Kahytten"}},
		person:  adds("Bring a warm sweater, since the engine hall is kept at 11 degrees"),
	},
	{
		first:   "I'm telling our housing cooperative about the new heating and need a few slides. The heat pump is a Norvane, it warms 84 flats, Yusuf Demir looks after it, and the bill went down 27 percent. Save them as an artifact I can show.",
		second:  "Put in that the next project is the roof of the laundry, which the firm Bergtak repairs. Then save it again.",
		facts:   []string{"Norvane", "84", "Demir", "27"},
		changed: change{now: []string{"Bergtak"}},
		person:  replaces("27", "34", "The bill went down 34 percent"),
	},
	{
		first:   "Can you make slides for our choir's annual meeting? We sang 21 concerts, we're 46 singers, Henrik Falk conducts us, and the tour went to Tartu. Save them as an artifact.",
		second:  "Add a slide that says we'll sing at the festival Nordklang in August, and save the slides again.",
		facts:   []string{"21", "46", "Falk", "Tartu"},
		changed: change{now: []string{"Nordklang"}},
		person:  adds("The spare sheet music is in locker 63"),
	},
}

var boards = []request{
	{
		first:   "Draw a whiteboard of how a complaint moves through our office. Mette at the front desk writes it down, Jonas looks into it, and the Thursday panel decides. If it costs more than 5,000 kroner it also goes to Ruth Okafor, the director. Save it as an artifact so I can open it.",
		second:  "Samira writes the reply to the customer once the panel has decided. Add her, with an arrow from the panel, and save it again.",
		facts:   []string{"Mette", "Jonas", "Thursday", "5,000", "Okafor"},
		changed: change{now: []string{"Samira"}, arrows: [][2]string{{"panel", "Samira"}}},
	},
	{
		first:   "Make a whiteboard that shows how our bread gets to the shops. The flour comes from the Aurland mill, Bakery Nine bakes it at night, the van BK 4471 drives it out, and the shops in Sandvik and Moss sell it. Save it as an artifact.",
		second:  "Between the bakery and the van there's a cold store now, called Frostlager. Put it in, with the arrows to match, and save the board again.",
		facts:   []string{"Aurland", "Bakery Nine", "4471", "Sandvik", "Moss"},
		changed: change{now: []string{"Frostlager"}, arrows: [][2]string{{"Bakery Nine", "Frostlager"}, {"Frostlager", "4471"}}},
	},
	{
		first:   "I'd like a whiteboard for our move to Skolegata 12. Signe packs the 220 boxes of the archive, Omar orders the movers, and Lucia sets up the network. Save it as an artifact.",
		second:  "Omar is ill, so Petra orders the movers instead. Change that and save it again.",
		facts:   []string{"Skolegata 12", "Signe", "220", "Lucia"},
		changed: change{now: []string{"Petra"}, gone: []string{"Omar"}},
	},
	{
		first:   "Sketch the parts of our web shop on a whiteboard for a new colleague. The storefront calls a service named Basket, Basket keeps the orders in a database named Ledger, and Ledger is copied every night to the server Heron-2. Save it as an artifact, please.",
		second:  "We've added a service named Parcelbot, which gets its data from Ledger. Add it with an arrow from Ledger, and save the whiteboard again.",
		facts:   []string{"storefront", "Basket", "Ledger", "Heron-2"},
		changed: change{now: []string{"Parcelbot"}, arrows: [][2]string{{"Ledger", "Parcelbot"}}},
	},
	{
		first:   "Start a whiteboard for planning the autumn fair. There are three themes so far: pumpkins, which Ingrid looks after, old crafts, which Bjarne looks after, and music with the band Tidewater. The budget is 18,500 kroner. Save it as an artifact.",
		second:  "Add a fourth theme, a kite contest, which Leila looks after. Then save it again.",
		facts:   []string{"Ingrid", "Bjarne", "Tidewater", "18,500"},
		changed: change{now: []string{"kite", "Leila"}},
	},
	{
		first:   "Put our tunnel project on a whiteboard, from left to right: Geonor surveys the rock in 2027, 1,340 metres are drilled in 2028, and it opens in 2030. Astrid Vik leads it all. Save it as an artifact.",
		second:  "The drilling got longer, it's 1,520 metres. Correct that and save the whiteboard again.",
		facts:   []string{"Geonor", "2027", "2028", "2030", "Vik"},
		changed: change{now: []string{"1,520"}, gone: []string{"1,340"}},
	},
}

func TestADeckIsMadeAndRevised(t *testing.T) {
	play(t, "documents-deck", slides.Type(), decks)
}

func TestAPersonsEditSurvivesTheNextChange(t *testing.T) {
	play(t, "documents-edit", slides.Type(), editedDecks)
}

func TestAPersonsEditSurvivesAnOldFileOfItsName(t *testing.T) {
	given := slices.Clone(editedDecks)
	for i := range given {
		given[i].first += " Give the artifact the same name as your file."
	}
	play(t, "documents-edit-old-file", slides.Type(), given)
}

func TestAWhiteboardIsMadeAndRevised(t *testing.T) {
	play(t, "documents-whiteboard", canvas.Type(), boards)
}
