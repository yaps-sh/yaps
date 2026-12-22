package account

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// Usernames are picked from these lists and shown in public, so every adjective
// has to be harmless next to every noun. Leave out anything about bodies, skin,
// smells, religion, nationality or age, and words that double as insults or
// slang.
var (
	adjectives = strings.Fields(`
		amber ample arctic autumn azure balmy bold brave breezy bright brisk bubbly calm candid careful cheerful
		chilly chirpy civil clever cloudy cobalt copper coral cosmic cosy crimson crisp curious dapper daring
		dazzling diligent distant dizzy dreamy eager earnest electric elegant emerald epic fabled famous fancy
		fearless fleet floral fluffy foggy frosty gallant gentle giddy gilded glad gleaming golden graceful grand
		grateful happy hazel helpful hidden honest humble indigo jade jaunty jolly jovial keen kind lavish leafy
		lilac lively lofty loyal lucky lunar magic maple marble mellow merry midnight mighty minty misty modest
		mossy neat nifty nimble noble opal orbital patient peaceful pebbled perky placid playful plucky polished
		polite proud quick quiet quirky radiant rapid roaming robust rosy royal rustic sage sandy sapphire scarlet
		serene shiny silent silver sincere snappy snowy solar sparkly speedy spiffy spry starry stellar steady
		sturdy sunny swift tidal tidy timely tranquil trusty turbo twinkly upbeat valiant velvet vibrant violet
		vivid wandering warm whimsical windy winter wise witty woodland zesty zippy
	`)
	nouns = strings.Fields(`
		acorn albatross alpaca anchor antelope apricot armadillo asteroid aurora avocado badger balloon banjo beacon
		biscuit bison bluebird bonsai boulder breeze bumblebee butterfly cactus canyon capybara caribou cashew cedar
		chameleon cheetah chestnut chinchilla chipmunk clover comet compass condor corgi crane cricket cupcake
		cypress dolphin dragonfly dumpling eagle echo elk ember falcon fern ferret fiddle finch firefly flamingo
		flannel fox gazelle gecko geyser glacier gopher grove hamster harbor hawk hedgehog heron hummingbird ibex
		iguana island jaguar jellyfish juniper kangaroo kayak kettle kingfisher kite kiwi koala ladybug lantern
		lark lemur leopard llama lobster lynx macaw mango marmot meadow meerkat meteor mongoose moose mountain
		narwhal nebula newt nutmeg oak ocelot octopus orchid osprey otter owl pancake panda papaya parrot pebble
		pelican penguin pepper pigeon pine pinecone planet platypus pretzel puffin pumpkin quail quokka raven reef
		reindeer river robin rocket salamander sandpiper satellite seahorse sequoia sparrow squirrel starfish
		starling stork sunflower swan teapot tiger toucan trout tulip turnip turtle viking violin waffle walnut
		walrus waterfall willow wolf wombat woodpecker wren yak zebra
	`)
)

// randomName returns a username like crimson-falcon. More words make a repeat
// far less likely, once an instance has used up many of the short ones.
func randomName(words int) string {
	parts := make([]string, 0, words)
	for len(parts) < words-1 {
		if w := pick(adjectives); len(parts) == 0 || parts[len(parts)-1] != w {
			parts = append(parts, w)
		}
	}
	return strings.Join(append(parts, pick(nouns)), "-")
}

func pick(words []string) string {
	n, err := rand.Int(rand.Reader, big.NewInt(int64(len(words))))
	if err != nil {
		panic("account: no randomness: " + err.Error())
	}
	return words[n.Int64()]
}
