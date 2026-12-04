package social

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestCheckPictureInputs(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	alt := "  The office's front door  "
	blank := "   "
	got, err := checkPictureInputs([]PictureInput{{MediaID: a, AltText: &alt}, {MediaID: b, AltText: &blank}})
	if err != nil || len(got) != 2 || *got[0].AltText != "The office's front door" || got[1].AltText != nil {
		t.Errorf("= %+v, %v", got, err)
	}
	long := strings.Repeat("é", MaxAltTextRunes+1)
	nul := "a\x00b"
	many := make([]PictureInput, MaxPictures+1)
	for i := range many {
		many[i] = PictureInput{MediaID: uuid.New()}
	}
	for name, in := range map[string][]PictureInput{
		"too many":  many,
		"twice":     {{MediaID: a}, {MediaID: a}},
		"no id":     {{}},
		"long alt":  {{MediaID: a, AltText: &long}},
		"not plain": {{MediaID: a, AltText: &nul}},
	} {
		var ie *InvalidError
		if _, err := checkPictureInputs(in); !errors.As(err, &ie) || ie.Field != "pictures" {
			t.Errorf("%s: %v", name, err)
		}
	}
	fine := strings.Repeat("é", MaxAltTextRunes)
	if _, err := checkPictureInputs([]PictureInput{{MediaID: a, AltText: &fine}}); err != nil {
		t.Errorf("%d characters: %v", MaxAltTextRunes, err)
	}
}

func TestCheckForPlatform(t *testing.T) {
	square := PostPicture{Width: 1080, Height: 1080}
	link := "https://example.org/office"
	// Facebook takes anything the post's own checks allow.
	if err := checkForPlatform(Facebook, strings.Repeat("a", 5000), nil, nil); err != nil {
		t.Errorf("Facebook: %v", err)
	}
	ok := map[string][]PostPicture{
		"square":   {square},
		"4:5":      {{Width: 1080, Height: 1350}},
		"1.91:1":   {{Width: 1080, Height: 566}},
		"carousel": {square, {Width: 1080, Height: 1350}},
	}
	for name, pics := range ok {
		if err := checkForPlatform(Instagram, "Our office is open.", &link, pics); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	var ie *InvalidError
	if err := checkForPlatform(Instagram, "Words only.", nil, nil); !errors.As(err, &ie) || !ie.Required || ie.Field != "pictures" {
		t.Errorf("no picture: %v", err)
	}
	for name, pics := range map[string][]PostPicture{
		"too tall": {{Width: 1000, Height: 1400}},
		"too wide": {{Width: 2000, Height: 1000}},
		"one bad":  {square, {Width: 400, Height: 1200}},
	} {
		if err := checkForPlatform(Instagram, "x", nil, pics); !errors.As(err, &ie) || ie.Field != "pictures" {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, text := range map[string]string{
		"long caption": strings.Repeat("a", 2200-len(link)),
		"31 hashtags":  strings.Repeat("#tag ", 31),
		"21 mentions":  strings.Repeat("@someone ", 21),
	} {
		if err := checkForPlatform(Instagram, text, &link, []PostPicture{square}); !errors.As(err, &ie) || ie.Field != "text" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := checkForPlatform(Instagram, strings.Repeat("#tag ", 30)+strings.Repeat("@someone ", 20), nil, []PostPicture{square}); err != nil {
		t.Errorf("30 hashtags and 20 mentions: %v", err)
	}
}
