package search

import (
	"slices"
	"testing"
)

// releaseCase is one row of the ParseRelease table. want holds every
// field of ReleaseInfo; rows spell all of them out.
type releaseCase struct {
	name string
	in   string
	want ReleaseInfo
}

// releaseCases is the table for TestParseRelease and the seed corpus of
// FuzzParseRelease. Rules cited as "rule N" are docs/search.md,
// "Release-name parser (release.go)".
var releaseCases = []releaseCase{
	// ---- Example table in docs/search.md (verbatim) ----
	{
		name: "example expanse episode web-dl ddp h.264",
		in:   "The.Expanse.S02E05.1080p.WEB-DL.DDP5.1.H.264-NTb",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "NTb",
			Season: 2, Episode: 5, Year: 0,
			TitleWords: []string{"the", "expanse"},
		},
	},
	{
		name: "example expanse season pack",
		in:   "The.Expanse.S02.1080p.BluRay.x264-ROVERS",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "ROVERS",
			Season: 2, Episode: -1, Year: 0,
			TitleWords: []string{"the", "expanse"},
		},
	},
	{
		// rule 7: Remux wins over BluRay (here Remux comes after BluRay);
		// DV.HDR10 and TrueHD.Atmos collect both; 7.1 ignored.
		name: "example dune remux dv hdr10 truehd atmos",
		in:   "Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR10.HEVC.TrueHD.Atmos.7.1-FGT",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "Remux", Codec: "H.265",
			HDR: []string{"DV", "HDR10"}, Audio: []string{"TrueHD", "Atmos"}, Group: "FGT",
			Season: -1, Episode: -1, Year: 2024,
			TitleWords: []string{"dune", "part", "two"},
		},
	},
	{
		// rule 5: last year candidate wins; rule 6: 2049 stays a title word;
		// rule 7: DTS-HD.MA is one value, 10bit ignored.
		name: "example blade runner 2049 with release year",
		in:   "Blade.Runner.2049.2017.1080p.BluRay.x265.10bit.DTS-HD.MA.5.1-SWTYBLZ",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.265",
			HDR: nil, Audio: []string{"DTS-HD MA"}, Group: "SWTYBLZ",
			Season: -1, Episode: -1, Year: 2017,
			TitleWords: []string{"blade", "runner", "2049"},
		},
	},
	{
		// rule 5: the first token is never a year.
		name: "example 2001 a space odyssey",
		in:   "2001.A.Space.Odyssey.1968.1080p.BluRay.x264-AMIABLE",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "AMIABLE",
			Season: -1, Episode: -1, Year: 1968,
			TitleWords: []string{"2001", "a", "space", "odyssey"},
		},
	},
	{
		// rule 5: 1917 is the first token, so no year; rule 6: m = 1080p.
		name: "example 1917 without year",
		in:   "1917.1080p.BluRay.x264-SPARKS",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "SPARKS",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"1917"},
		},
	},
	{
		name: "example slow horses with spaces",
		in:   "Slow Horses S03E01 720p HDTV x264-SYNCOPY",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "SYNCOPY",
			Season: 3, Episode: 1, Year: 0,
			TitleWords: []string{"slow", "horses"},
		},
	},
	{
		// rule 1: trailing [rartv] stripped; rule 7: WEB -> WEB-DL, bare HDR.
		name: "example severance hdr web h265 rartv tag",
		in:   "Severance.S01E09.HDR.2160p.WEB.H265-GGEZ[rartv]",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "WEB-DL", Codec: "H.265",
			HDR: []string{"HDR"}, Audio: nil, Group: "GGEZ",
			Season: 1, Episode: 9, Year: 0,
			TitleWords: []string{"severance"},
		},
	},
	{
		// rule 4: 1x02 form; rule 3: underscores split; no "-" so no group.
		name: "example underscores 1x02 dvdrip xvid",
		in:   "show_name_1x02_dvdrip_xvid",
		want: ReleaseInfo{
			Resolution: "", Source: "DVDRip", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "",
			Season: 1, Episode: 2, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 2: WEB-DL at the end is not a group.
		name: "example web-dl at end is not a group",
		in:   "Some.Movie.2019.WEB-DL",
		want: ReleaseInfo{
			Resolution: "", Source: "WEB-DL", Codec: "",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"some", "movie"},
		},
	},
	{
		name: "example concert flac",
		in:   "Concert.2023.FLAC-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "", Codec: "",
			HDR: nil, Audio: []string{"FLAC"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2023,
			TitleWords: []string{"concert"},
		},
	},
	{
		// rule 6: no marker, all tokens are title words.
		name: "example random words",
		in:   "random words",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"random", "words"},
		},
	},

	// ---- Rule 1: stripping ----
	{
		name: "eztv tag and nzb suffix stripped",
		in:   "Show.Name.S05E10.720p.HDTV.x264-KILLERS[eztv].nzb",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "KILLERS",
			Season: 5, Episode: 10, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 1: the tag is stripped first, then the whitespace before it.
		name: "eztv tag after space stripped",
		in:   "Show.Name.S05E10.720p.HDTV.x264-KILLERS [eztv]",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "KILLERS",
			Season: 5, Episode: 10, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 1: a trailing bracket with a recognised tag is kept.
		name: "trailing bracket with resolution kept",
		in:   "Show.S01E01.[1080p]",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "", Codec: "",
			HDR: nil, Audio: nil, Group: "",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 1: a trailing bracket with a multi-token tag is kept, and
		// "DL]" is not a group.
		name: "trailing bracket with web-dl kept",
		in:   "Show.S01E01.720p [WEB-DL]",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEB-DL", Codec: "",
			HDR: nil, Audio: nil, Group: "",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 1: a trailing bracket with a year is kept.
		name: "trailing bracket with year kept",
		in:   "Movie Name [2019]",
		want: ReleaseInfo{
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 1: a trailing bracket without a tag or year is stripped,
		// so the group is found.
		name: "trailing rarbg bracket stripped after group",
		in:   "Movie.2019.1080p-GRP[rarbg]",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "", Codec: "",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 1: ".nzb" in any case.
		name: "uppercase NZB suffix stripped",
		in:   "Movie.Name.2019.1080p.BluRay.x264-GRP.NZB",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 1: surrounding whitespace is trimmed before the group is read.
		name: "surrounding whitespace trimmed",
		in:   "  Movie.Name.2019.1080p.BluRay.x264-GRP \t",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 1 strips only ".nzb"; rule 2: "GRP.mkv" has a dot, so no group.
		name: "other file extension leaves no group",
		in:   "Movie.Name.2019.720p.HDTV.x264-GRP.mkv",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},

	// ---- Rule 3: separators ----
	{
		name: "spaces and parentheses around year",
		in:   "Movie Name (2019) 1080p BluRay x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		name: "square brackets around year mid name",
		in:   "Movie Name [2019] 720p WEBRip x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEBRip", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		name: "braces around year 576p dvdrip",
		in:   "Movie.Name.{2018}.576p.DVDRip.XviD-GRP",
		want: ReleaseInfo{
			Resolution: "576p", Source: "DVDRip", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2018,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		name: "underscores with group",
		in:   "Movie_Name_2010_720p_BluRay_x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2010,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 3: matching is case-insensitive; group keeps its original text.
		name: "all lowercase",
		in:   "the.expanse.s02e05.1080p.web-dl.ddp5.1.h.264-ntb",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "ntb",
			Season: 2, Episode: 5, Year: 0,
			TitleWords: []string{"the", "expanse"},
		},
	},
	{
		name: "mixed case",
		in:   "ThE.sHoW.s01E01.720P.hdtv.X264-Grp",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "Grp",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"the", "show"},
		},
	},

	// ---- Rule 2: group ----
	{
		name: "no dash means no group",
		in:   "Movie.2019.1080p.WEBRip.x264",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEBRip", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2: the candidate must be 1-30 characters; empty is no group.
		name: "trailing dash with empty group",
		in:   "Movie.2019.1080p.BluRay.x264-",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2: 30 characters is the upper bound.
		name: "group of 30 characters",
		in:   "Movie.2019.1080p.BluRay.x264-ABCDEFGHIJKLMNOPQRSTUVWXYZ0123",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2: 31 characters is no group; the text becomes a plain token.
		name: "group of 31 characters is not a group",
		in:   "Movie.2019.1080p.BluRay.x264-ABCDEFGHIJKLMNOPQRSTUVWXYZ01234",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "group with underscore",
		in:   "Movie.2019.720p.HDTV.x264-Some_Grp",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "Some_Grp",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2: Blu-Ray at the end is not a group.
		name: "blu-ray at end is not a group",
		in:   "Movie.Name.2012.1080p.Blu-Ray",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2012,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 2: MPEG-2 at the end is not a group; rule 7: DVDR -> DVD.
		name: "mpeg-2 at end is not a group dvdr",
		in:   "Old.Movie.1999.DVDR.MPEG-2",
		want: ReleaseInfo{
			Resolution: "", Source: "DVD", Codec: "MPEG-2",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 1999,
			TitleWords: []string{"old", "movie"},
		},
	},
	{
		// rule 2: VC-1 at the end is not a group.
		name: "vc-1 at end is not a group",
		in:   "Classic.Film.1985.1080p.BluRay.VC-1",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "VC-1",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 1985,
			TitleWords: []string{"classic", "film"},
		},
	},
	{
		// rule 2: DTS-X at the end is not a group; rule 7: DTS-X -> DTS:X only.
		name: "dts-x at end is not a group",
		in:   "Movie.2019.2160p.BluRay.x265.DTS-X",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "BluRay", Codec: "H.265",
			HDR: nil, Audio: []string{"DTS:X"}, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2: DTS-HD at the end is not a group; rule 7: DTS-HD -> DTS-HD MA.
		name: "dts-hd at end is not a group",
		in:   "Movie.2019.1080p.BluRay.x264.DTS-HD",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: []string{"DTS-HD MA"}, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 2 + rule 3: the multi-token check is case-insensitive.
		name: "lowercase web-dl at end is not a group",
		in:   "some.movie.2019.web-dl",
		want: ReleaseInfo{
			Resolution: "", Source: "WEB-DL", Codec: "",
			HDR: nil, Audio: nil, Group: "",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"some", "movie"},
		},
	},
	{
		// rule 2: known limitation, a bare X-Men reads Men as the group.
		name: "bare x-men reads men as group",
		in:   "X-Men",
		want: ReleaseInfo{
			Season: -1, Episode: -1, Group: "Men",
			TitleWords: []string{"x"},
		},
	},
	{
		// rule 2: the last "-" belongs to the group, so X-Men stays in the title.
		name: "x-men with group keeps both title words",
		in:   "X-Men.2000.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2000,
			TitleWords: []string{"x", "men"},
		},
	},

	// ---- Rule 4: season/episode ----
	{
		// rule 4: the episode is the first one.
		name: "multi-episode glued",
		in:   "Show.Name.S01E02E03.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 2, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 4: S01E02-E03 tokenizes to S01E02, E03.
		name: "multi-episode with dash",
		in:   "Show.Name.S01E02-E03.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 2, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 4: S03 alone is a season pack.
		name: "season pack",
		in:   "Show.Name.S03.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 3, Episode: -1, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		name: "season zero special",
		in:   "Show.Name.S00E01.Special.720p.WEB.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 0, Episode: 1, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		name: "1x02 form",
		in:   "Show.Name.1x02.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 2, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 4: 1920x1080 is not NxNN; it is not a resolution either.
		name: "1920x1080 is not season episode",
		in:   "Movie.Name.2015.1920x1080.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2015,
			TitleWords: []string{"movie", "name"},
		},
	},
	{
		// rule 4: 12x345 is the upper bound of the NxNN form (2 and 3 digits).
		name: "12x345 upper bound",
		in:   "Show.12x345.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 12, Episode: 345, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 4: the episode in NxNN needs 2-3 digits; rule 6: m = HDTV.
		name: "1x2 is not season episode",
		in:   "Show.1x2.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"show", "1x2"},
		},
	},
	{
		// rule 4: season 1-3 digits, episode 1-4 digits (upper bounds).
		name: "S100E1000 upper bound",
		in:   "Show.S100E1000.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 100, Episode: 1000, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 4: a four-digit season is not a marker.
		name: "S1000E01 is not season episode",
		in:   "Show.S1000E01.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"show", "s1000e01"},
		},
	},
	{
		// rule 4: a five-digit episode is not a marker.
		name: "S01E12345 is not season episode",
		in:   "Show.S01E12345.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"show", "s01e12345"},
		},
	},
	{
		// rule 4: a token at index 0 counts; rule 6: m = 0, no title words.
		name: "season episode at index 0",
		in:   "S01E01.Pilot.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: nil,
		},
	},
	{
		// rule 4: the first matching token wins.
		name: "first season episode token wins",
		in:   "Show.Name.S02E05.S02E06.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 2, Episode: 5, Year: 0,
			TitleWords: []string{"show", "name"},
		},
	},

	// ---- Rule 5: year ----
	{
		// rule 5: daily show gets the year and no season/episode.
		name: "daily show date",
		in:   "Show.Name.2024.03.15.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2024,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 5/6: year before season/episode; m is the year.
		name: "year and season episode",
		in:   "Show.Name.2019.S01E01.1080p.WEB.h264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 2019,
			TitleWords: []string{"show", "name"},
		},
	},
	{
		// rule 5: a year after the season/episode token is not a candidate.
		name: "year after season episode is ignored",
		in:   "Show.S01E01.2019.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 5: a year after the first resolution token is not a candidate.
		name: "year after resolution is ignored",
		in:   "Movie.1080p.2019.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 5: 13 is not four digits.
		name: "apollo 13 number in title",
		in:   "Apollo.13.1995.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 1995,
			TitleWords: []string{"apollo", "13"},
		},
	},
	{
		// rule 5: 4400 is outside 1900-2099.
		name: "the 4400 is not a year",
		in:   "The.4400.S01E01.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"the", "4400"},
		},
	},
	{
		name: "24 is a title word",
		in:   "24.S01E01.720p.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"24"},
		},
	},
	{
		// rule 5: 1917.2019.1080p -> 2019.
		name: "1917 with release year",
		in:   "1917.2019.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"1917"},
		},
	},
	{
		// rule 5: source tokens do not end the candidates; rule 7: Web at
		// index 1 is before m and is not read as a source.
		name: "charlottes web",
		in:   "Charlottes.Web.2006.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2006,
			TitleWords: []string{"charlottes", "web"},
		},
	},
	{
		// rule 8: an apostrophe inside a word is removed: Charlotte's -> charlottes.
		name: "apostrophe inside title word",
		in:   "Charlotte's.Web.2006.720p.DVDRip.XviD-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "DVDRip", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2006,
			TitleWords: []string{"charlottes", "web"},
		},
	},
	{
		// rule 8, curly apostrophe: Grey’s -> greys.
		name: "curly apostrophe inside title word",
		in:   "Grey’s.Anatomy.2005.720p.DVDRip.XviD-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "DVDRip", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2005,
			TitleWords: []string{"greys", "anatomy"},
		},
	},
	{
		// rule 5: known limitation, Blade.Runner.2049.1080p reads 2049.
		name: "blade runner 2049 without release year",
		in:   "Blade.Runner.2049.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2049,
			TitleWords: []string{"blade", "runner"},
		},
	},
	{
		// rule 5: 1899 is below the range.
		name: "year 1899 is not a year",
		in:   "Movie.1899.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"movie", "1899"},
		},
	},
	{
		name: "year 1900 lower bound",
		in:   "Movie.1900.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 1900,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "year 2099 upper bound",
		in:   "Movie.2099.720p.WEB.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2099,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 5: 2100 is above the range.
		name: "year 2100 is not a year",
		in:   "Movie.2100.720p.WEB.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"movie", "2100"},
		},
	},
	{
		// rule 8: normalization keeps non-ASCII letters, lowercased.
		name: "non-ascii title",
		in:   "Amélie.2001.1080p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2001,
			TitleWords: []string{"amélie"},
		},
	},

	// ---- Rules 6/7: title end, title words that look like tags ----
	{
		// rule 7: Opus at index 0 is a title word, not audio.
		name: "opus as title",
		in:   "Opus.2025.1080p.WEB-DL.DDP5.1.H.264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2025,
			TitleWords: []string{"opus"},
		},
	},
	{
		// rule 7: Web before the season/episode is a title word.
		name: "web as title word",
		in:   "The.Web.S01E01.1080p.WEBRip.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEBRip", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"the", "web"},
		},
	},
	{
		// rule 7: Atmos at index 0 is a title word, not audio.
		name: "atmos as title",
		in:   "Atmos.2020.720p.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2020,
			TitleWords: []string{"atmos"},
		},
	},
	{
		// rule 6: no season/episode, year or resolution; m = first source.
		name: "source token is the title end",
		in:   "Some.Show.HDTV.XviD-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "HDTV", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"some", "show"},
		},
	},
	{
		// rule 6: no marker, all tokens are title words; rule 7: tags are
		// still read from index >= 1.
		name: "no marker reads tags from index 1",
		in:   "Live.at.Wembley.FLAC-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "", Codec: "",
			HDR: nil, Audio: []string{"FLAC"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 0,
			TitleWords: []string{"live", "at", "wembley", "flac"},
		},
	},
	{
		// rule 7: no marker, a codec at index 0 is not read.
		name: "no marker codec at index 0 ignored",
		in:   "x264.Encoding.Guide",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"x264", "encoding", "guide"},
		},
	},
	{
		// rule 6: a source at index 0 is not the title end; rule 7: not read.
		name: "no marker source at index 0 ignored",
		in:   "WEB.Design.Basics",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"web", "design", "basics"},
		},
	},
	{
		// rule 6: a resolution at index 0 is not the title end; rule 7: not read.
		name: "no marker resolution at index 0 ignored",
		in:   "1080p.Test.Pattern",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"1080p", "test", "pattern"},
		},
	},
	{
		name: "no tags with spaces",
		in:   "Some Documentary Title",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"some", "documentary", "title"},
		},
	},
	{
		// rule 6: an obfuscated name is one title word.
		name: "obfuscated hash",
		in:   "a3f9c81e7b2d4f60a1c5e9d7b3f28c41",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"a3f9c81e7b2d4f60a1c5e9d7b3f28c41"},
		},
	},
	{
		name: "obfuscated hash with nzb suffix",
		in:   "a3f9c81e7b2d4f60a1c5e9d7b3f28c41.nzb",
		want: ReleaseInfo{
			Season: -1, Episode: -1,
			TitleWords: []string{"a3f9c81e7b2d4f60a1c5e9d7b3f28c41"},
		},
	},
	{
		// rule 8: TitleWords is nil when there are no tokens.
		name: "empty string",
		in:   "",
		want: ReleaseInfo{Season: -1, Episode: -1},
	},
	{
		name: "whitespace only",
		in:   " \t\n ",
		want: ReleaseInfo{Season: -1, Episode: -1},
	},

	// ---- Rule 7: token tables ----
	// Resolution.
	{
		name: "480p dvdrip xvid mp3",
		in:   "Old.Show.S01E01.480p.DVDRip.XviD.MP3-GRP",
		want: ReleaseInfo{
			Resolution: "480p", Source: "DVDRip", Codec: "XviD",
			HDR: nil, Audio: []string{"MP3"}, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"old", "show"},
		},
	},
	{
		// rule 7: 4K -> 2160p.
		name: "4k hdr hevc",
		in:   "Movie.2019.4K.HDR.HEVC-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "", Codec: "H.265",
			HDR: []string{"HDR"}, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: UHD -> 2160p.
		name: "uhd bluray x265",
		in:   "Movie.2019.UHD.BluRay.x265-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "BluRay", Codec: "H.265",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: 1080i -> 1080p; MPEG-2 spans two tokens mid-name.
		name: "1080i hdtv mpeg-2 ac3",
		in:   "Sports.Event.2024.1080i.HDTV.MPEG-2.AC3-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "HDTV", Codec: "MPEG-2",
			HDR: nil, Audio: []string{"AC3"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2024,
			TitleWords: []string{"sports", "event"},
		},
	},
	{
		// rule 7: a bare 1080 is ignored.
		name: "bare 1080 is not a resolution",
		in:   "Movie.2019.1080.BluRay.x264-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: first match wins for resolution and codec.
		name: "first resolution and codec win",
		in:   "Movie.2018.720p.BluRay.1080p.x264.HEVC-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2018,
			TitleWords: []string{"movie"},
		},
	},
	// Source.
	{
		name: "bdrip",
		in:   "Movie.2019.720p.BDRip.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "brrip",
		in:   "Movie.2019.1080p.BRRip.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: Blu-Ray and DTS-HD.MA mid-name; AVC -> H.264.
		name: "blu-ray avc dts-hd ma mid name",
		in:   "Movie.2019.1080p.Blu-Ray.AVC.DTS-HD.MA.5.1-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: []string{"DTS-HD MA"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "bdremux",
		in:   "Movie.2019.1080p.BDRemux.AVC.DTS-HD.MA.5.1-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "Remux", Codec: "H.264",
			HDR: nil, Audio: []string{"DTS-HD MA"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: Remux after BluRay still wins; TrueHD.7.1.Atmos.
		name: "remux after bluray wins truehd 7.1 atmos",
		in:   "Movie.2020.1080p.BluRay.REMUX.AVC.TrueHD.7.1.Atmos-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "Remux", Codec: "H.264",
			HDR: nil, Audio: []string{"TrueHD", "Atmos"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2020,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: Remux before BluRay wins; HDR10Plus -> HDR10+.
		name: "remux before bluray wins hdr10plus",
		in:   "Movie.2020.2160p.Remux.BluRay.HEVC.DV.HDR10Plus-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "Remux", Codec: "H.265",
			HDR: []string{"DV", "HDR10+"}, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2020,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "webdl without dash",
		in:   "Show.S01E01.1080p.WEBDL.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 7: first source wins when neither is Remux.
		name: "first source wins",
		in:   "Show.S01E01.720p.WEBRip.HDTV.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "WEBRip", Codec: "H.264",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		name: "dvd",
		in:   "Old.Movie.1995.DVD.XviD-GRP",
		want: ReleaseInfo{
			Resolution: "", Source: "DVD", Codec: "XviD",
			HDR: nil, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 1995,
			TitleWords: []string{"old", "movie"},
		},
	},
	// Codec.
	{
		// rule 7: H.265 spans two tokens; DDP5.1 -> EAC3.
		name: "h.265 ddp atmos dv",
		in:   "Show.S01E01.2160p.WEB-DL.DDP5.1.Atmos.DV.H.265-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "WEB-DL", Codec: "H.265",
			HDR: []string{"DV"}, Audio: []string{"EAC3", "Atmos"}, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 7: Opus is audio after m.
		name: "av1 opus 5.1",
		in:   "Show.S01E03.1080p.WEBRip.Opus.5.1.AV1-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEBRip", Codec: "AV1",
			HDR: nil, Audio: []string{"Opus"}, Group: "GRP",
			Season: 1, Episode: 3, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	// HDR.
	{
		name: "dovi",
		in:   "Movie.2021.2160p.WEB-DL.DoVi.HEVC-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "WEB-DL", Codec: "H.265",
			HDR: []string{"DV"}, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2021,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: Dolby.Vision -> DV; HDR10+ keeps its "+" (rule 3).
		name: "dolby vision hdr10+ truehd",
		in:   "Movie.2021.2160p.BluRay.Dolby.Vision.HDR10+.HEVC.TrueHD-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "BluRay", Codec: "H.265",
			HDR: []string{"DV", "HDR10+"}, Audio: []string{"TrueHD"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2021,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "hlg",
		in:   "Nature.Doc.2022.2160p.HLG.HEVC-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "", Codec: "H.265",
			HDR: []string{"HLG"}, Audio: nil, Group: "GRP",
			Season: -1, Episode: -1, Year: 2022,
			TitleWords: []string{"nature", "doc"},
		},
	},
	{
		// rule 7: HDR and audio collect without duplicates (DoVi = DV,
		// DD5.1 = AC3).
		name: "duplicate hdr and audio collapsed",
		in:   "Movie.2021.2160p.WEB-DL.DV.HDR10.DoVi.HDR10.HEVC.AC3.DD5.1-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "WEB-DL", Codec: "H.265",
			HDR: []string{"DV", "HDR10"}, Audio: []string{"AC3"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2021,
			TitleWords: []string{"movie"},
		},
	},
	// Audio.
	{
		// rule 7: AAC2 carries a glued channel digit; 0 is a bare number.
		name: "aac2.0",
		in:   "Show.S01E01.1080p.WEB-DL.AAC2.0.H.264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"AAC"}, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 3: "+" stays in DD+.
		name: "dd+ alone",
		in:   "Show.S02E01.1080p.WEB.DD+.H.264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "GRP",
			Season: 2, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 7: DD+ with a glued channel digit.
		name: "dd+5.1",
		in:   "Show.S02E02.1080p.WEB-DL.DD+5.1.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "GRP",
			Season: 2, Episode: 2, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		name: "ddp without channels with atmos",
		in:   "Show.S01E04.1080p.WEB-DL.DDP.Atmos.H.264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3", "Atmos"}, Group: "GRP",
			Season: 1, Episode: 4, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 7: EAC3 is a name, not E-AC with 3 channels.
		name: "eac3",
		in:   "Show.S01E01.720p.HDTV.EAC3.x264-GRP",
		want: ReleaseInfo{
			Resolution: "720p", Source: "HDTV", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"show"},
		},
	},
	{
		// rule 7: audio values in name order.
		name: "dts then ac3 in name order",
		in:   "Movie.2020.1080p.BluRay.DTS.AC3.x264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "BluRay", Codec: "H.264",
			HDR: nil, Audio: []string{"DTS", "AC3"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2020,
			TitleWords: []string{"movie"},
		},
	},
	{
		name: "dtsx",
		in:   "Movie.2019.2160p.BluRay.DTSX.x265-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "BluRay", Codec: "H.265",
			HDR: nil, Audio: []string{"DTS:X"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2019,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: TrueHD7 carries a glued channel digit.
		name: "truehd7.1 atmos glued",
		in:   "Movie.2020.2160p.BluRay.REMUX.HEVC.TrueHD7.1.Atmos-GRP",
		want: ReleaseInfo{
			Resolution: "2160p", Source: "Remux", Codec: "H.265",
			HDR: nil, Audio: []string{"TrueHD", "Atmos"}, Group: "GRP",
			Season: -1, Episode: -1, Year: 2020,
			TitleWords: []string{"movie"},
		},
	},
	{
		// rule 7: PROPER, AMZN, 10bit and 5.1 are ignored.
		name: "proper amzn 10bit ignored",
		in:   "The.Show.S01E01.PROPER.1080p.AMZN.WEB-DL.DDP5.1.10bit.H.264-GRP",
		want: ReleaseInfo{
			Resolution: "1080p", Source: "WEB-DL", Codec: "H.264",
			HDR: nil, Audio: []string{"EAC3"}, Group: "GRP",
			Season: 1, Episode: 1, Year: 0,
			TitleWords: []string{"the", "show"},
		},
	},
}

func TestParseRelease(t *testing.T) {
	t.Parallel()
	seen := make(map[string]bool, len(releaseCases))
	for _, tc := range releaseCases {
		if seen[tc.name] {
			t.Fatalf("duplicate case name %q", tc.name)
		}
		seen[tc.name] = true
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ParseRelease(tc.in)
			releaseDiff(t, tc.in, got, tc.want)
		})
	}
}

// releaseDiff reports every field of got that differs from want. nil and
// empty slices are equal.
func releaseDiff(t *testing.T, in string, got, want ReleaseInfo) {
	t.Helper()
	strField := func(field, g, w string) {
		if g != w {
			t.Errorf("ParseRelease(%q).%s = %q, want %q", in, field, g, w)
		}
	}
	intField := func(field string, g, w int) {
		if g != w {
			t.Errorf("ParseRelease(%q).%s = %d, want %d", in, field, g, w)
		}
	}
	sliceField := func(field string, g, w []string) {
		if !releaseEqualStrings(g, w) {
			t.Errorf("ParseRelease(%q).%s = %q, want %q", in, field, g, w)
		}
	}
	strField("Resolution", got.Resolution, want.Resolution)
	strField("Source", got.Source, want.Source)
	strField("Codec", got.Codec, want.Codec)
	sliceField("HDR", got.HDR, want.HDR)
	sliceField("Audio", got.Audio, want.Audio)
	strField("Group", got.Group, want.Group)
	intField("Season", got.Season, want.Season)
	intField("Episode", got.Episode, want.Episode)
	intField("Year", got.Year, want.Year)
	sliceField("TitleWords", got.TitleWords, want.TitleWords)
}

// releaseEqualStrings compares two string slices, treating nil and empty
// as equal.
func releaseEqualStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return slices.Equal(a, b)
}

// TestParseReleaseTagCoverage guards the table itself: every canonical
// value of search-syntax.md's res/source/codec/hdr/audio tables appears
// in at least one expected row.
func TestParseReleaseTagCoverage(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for _, tc := range releaseCases {
		w := tc.want
		seen["res:"+w.Resolution] = true
		seen["source:"+w.Source] = true
		seen["codec:"+w.Codec] = true
		for _, v := range w.HDR {
			seen["hdr:"+v] = true
		}
		for _, v := range w.Audio {
			seen["audio:"+v] = true
		}
	}
	check := func(prefix string, values []string) {
		for _, v := range values {
			if !seen[prefix+v] {
				t.Errorf("no row expects %s%s", prefix, v)
			}
		}
	}
	check("res:", releaseResolutions)
	check("source:", releaseSources)
	check("codec:", releaseCodecs)
	check("hdr:", releaseHDRs)
	check("audio:", releaseAudios)
}

// Canonical display values from docs/search-syntax.md (res:, source:,
// codec:, hdr:, audio:).
var (
	releaseResolutions = []string{"480p", "576p", "720p", "1080p", "2160p"}
	releaseSources     = []string{"Remux", "BluRay", "WEB-DL", "WEBRip", "HDTV", "DVDRip", "DVD"}
	releaseCodecs      = []string{"H.264", "H.265", "AV1", "XviD", "MPEG-2", "VC-1"}
	releaseHDRs        = []string{"DV", "HDR10+", "HDR10", "HDR", "HLG"}
	releaseAudios      = []string{
		"AAC", "AC3", "EAC3", "DTS", "DTS-HD MA", "DTS:X",
		"TrueHD", "Atmos", "FLAC", "Opus", "MP3",
	}
)
