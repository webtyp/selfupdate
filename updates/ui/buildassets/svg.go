package buildassets

import (
	"webtyp.com/selfupdate/updates/ui"
	"webtyp.com/svg"
	"webtyp.com/svg/sprite"
)

// IconSvg returns the circular-arrow icon for the Updates screen.
func IconSvg() *sprite.Sprite {
	return sprite.NewSprite(
		sprite.Define(svg.Icon(ui.ID), "0 0 16 16",
			sprite.Path("M8 2a6 6 0 1 0 5.66 8H12a4.5 4.5 0 1 1-1.06-4.74L9.25 7H14V2.25l-1.93 1.93A5.98 5.98 0 0 0 8 2z"),
		),
	)
}
