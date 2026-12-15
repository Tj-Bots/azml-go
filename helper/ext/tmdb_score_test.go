package ext

import "testing"

func TestTmdbScore(t *testing.T) {
	exact := tmdbScore("The Batman", "2022", []string{"The Batman"}, "2022-03-01", 10)
	other := tmdbScore("The Batman", "2022", []string{"Batman Begins"}, "2005-06-01", 99)
	if exact <= other || tmdbScore("Dune", "", []string{"Something Else"}, "", 50) != 0 {
		t.Fatalf("%v %v", exact, other)
	}
	if tmdbScore("Dune", "2021", []string{"Dune"}, "2021-10-01", 5) <= tmdbScore("Dune", "2021", []string{"Dune"}, "1984-12-01", 5) {
		t.Fatal("year")
	}
}
