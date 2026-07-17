package main

import "testing"

// HTML nach dem echten RSI-Pledges-Aufbau: ein Ship-Item, ein Vehicle-Item und
// mehrere Nicht-Schiffe (Gear/Skin/Insurance), die der kind-Filter aussortiert.
const sampleHTML = `
<div class="item">
  <div class="text">
    <div class="title">Ironclad</div>
    <div class="kind">Ship</div>
    <div class="liner">Drake Interplanetary (<span>DRAK</span>)</div>
  </div>
</div>
<div class="item">
  <div class="text">
    <div class="title">Novikov &quot;Ascension&quot; Helmet</div>
    <div class="kind">Armor</div>
  </div>
</div>
<div class="item">
  <div class="text">
    <div class="title">UTV - Reckoner Paint</div>
    <div class="kind">Skin</div>
  </div>
</div>
<div class="item">
  <div class="text">
    <div class="title">Lifetime Insurance</div>
    <div class="kind">Insurance</div>
  </div>
</div>
<div class="item">
  <div class="text">
    <div class="title">Cyclone</div>
    <div class="kind">Vehicle</div>
    <div class="liner">Tumbril Land Systems (<span>TMBL</span>)</div>
  </div>
</div>`

func TestParsePledges(t *testing.T) {
	ships := parsePledges(sampleHTML)
	if len(ships) != 2 {
		t.Fatalf("erwartet 2 (Ship+Vehicle, ohne Gear/Skin/Insurance), bekommen %d: %+v", len(ships), ships)
	}
	if ships[0].Name != "Ironclad" || ships[0].Manufacturer != "Drake Interplanetary" || ships[0].Kind != "Ship" {
		t.Errorf("Ship falsch: %+v", ships[0])
	}
	if ships[1].Name != "Cyclone" || ships[1].Manufacturer != "Tumbril Land Systems" || ships[1].Kind != "Vehicle" {
		t.Errorf("Vehicle falsch: %+v", ships[1])
	}
}
