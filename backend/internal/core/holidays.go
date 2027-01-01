package core

import (
	"strconv"
	"strings"
	"time"
)

// The days when a whole country stays at home: people listen as on a Sunday. Only the public holidays that hold everywhere in a
// country, not those of a region. MMDD is a date, E+1 a number of days from Easter (O from the Orthodox one), MM/2/1 the second Monday of
// a month, MM/-1/1 the last one.
var holidays = map[string]string{
	"IT": "0101 0106 E+1 0425 0501 0602 0815 1004 1101 1208 1225 1226",
	"SM": "0101 0106 E+1 0501 0815 1101 1208 1225 1226",
	"VA": "0101 0106 E+1 0501 0815 1101 1208 1225 1226",
	"CH": "0101 E+39 0801 1225",
	"FR": "0101 E+1 0501 0508 E+39 E+50 0714 0815 1101 1111 1225",
	"BE": "0101 E+1 0501 E+39 E+50 0721 0815 1101 1111 1225",
	"LU": "0101 E+1 0501 0509 E+39 E+50 0623 0815 1101 1225 1226",
	"NL": "0101 E+1 0427 E+39 E+50 1225 1226",
	"DE": "0101 E-2 E+1 0501 E+39 E+50 1003 1225 1226",
	"AT": "0101 0106 E+1 0501 E+39 E+50 E+60 0815 1026 1101 1208 1225 1226",
	"ES": "0101 0106 E-2 0501 0815 1012 1101 1206 1208 1225",
	"PT": "0101 E-2 0425 0501 E+60 0610 0815 1005 1101 1201 1208 1225",
	"GB": "0101 E-2 05/1/1 05/-1/1 1225 1226",
	"IE": "0101 0317 E+1 05/1/1 06/1/1 08/1/1 10/-1/1 1225 1226",
	"DK": "0101 E-3 E-2 E+1 E+39 E+50 1225 1226",
	"NO": "0101 E-3 E-2 E+1 0501 0517 E+39 E+50 1225 1226",
	"SE": "0101 0106 E-2 E+1 0501 E+39 0606 1225 1226",
	"FI": "0101 0106 E-2 E+1 0501 E+39 1206 1225 1226",
	"PL": "0101 0106 E+1 0501 0503 E+60 0815 1101 1111 1224 1225 1226",
	"CZ": "0101 E-2 E+1 0501 0508 0705 0706 0928 1028 1117 1224 1225 1226",
	"SK": "0101 0106 E-2 E+1 0501 0705 0829 1101 1224 1225 1226",
	"HU": "0101 0315 E-2 E+1 0501 E+50 0820 1023 1101 1225 1226",
	"SI": "0101 0102 0208 E+1 0427 0501 0502 0625 0815 1031 1101 1225 1226",
	"HR": "0101 0106 E+1 0501 0530 E+60 0622 0805 0815 1101 1118 1225 1226",
	"RO": "0101 0102 0106 0107 0124 O-2 O+1 0501 0601 O+50 0815 1130 1201 1225 1226",
	"GR": "0101 0106 O-48 0325 O-2 O+1 0501 O+50 0815 1028 1225 1226",
	"BG": "0101 0303 O-2 O+1 0501 0506 0524 0906 0922 1224 1225 1226",
	"UA": "", // since 2022 nobody stays at home
	"RU": "0101 0102 0103 0104 0105 0106 0107 0108 0223 0308 0501 0509 0612 1104",
	"TR": "0101 0423 0501 0519 0715 0830 1029",
	"US": "0101 01/3/1 02/3/1 05/-1/1 0619 0704 09/1/1 11/4/4 1225",
	"CA": "0101 E-2 0701 09/1/1 1225",
	"BR": "0101 E-2 0421 0501 0907 1012 1102 1115 1120 1225",
	"AR": "0101 E-48 E-47 0324 0402 E-2 0501 0525 0709 1208 1225",
	"MX": "0101 02/1/1 03/3/1 0501 0916 11/3/1 1225",
	"AU": "0101 0126 E-2 E+1 0425 1225 1226",
	"NZ": "0101 0102 0206 E-2 E+1 0425 06/1/1 10/4/1 1225 1226",
	"JP": "0101 01/2/1 0211 0223 0429 0503 0504 0505 07/3/1 0811 09/3/1 10/2/1 1103 1123",
}

// zoneCountry tells the country of a time zone, where there is only one. The others have to be chosen.
var zoneCountry = map[string]string{"Europe/Rome": "IT", "Europe/San_Marino": "SM", "Europe/Vatican": "VA", "Europe/Zurich": "CH", "Europe/Paris": "FR", "Europe/Brussels": "BE", "Europe/Luxembourg": "LU", "Europe/Amsterdam": "NL", "Europe/Berlin": "DE", "Europe/Vienna": "AT",
	"Europe/Madrid": "ES", "Atlantic/Canary": "ES", "Europe/Lisbon": "PT", "Atlantic/Madeira": "PT", "Atlantic/Azores": "PT", "Europe/London": "GB", "Europe/Dublin": "IE", "Europe/Copenhagen": "DK", "Europe/Oslo": "NO", "Europe/Stockholm": "SE", "Europe/Helsinki": "FI", "Europe/Warsaw": "PL", "Europe/Prague": "CZ",
	"Europe/Bratislava": "SK", "Europe/Budapest": "HU", "Europe/Ljubljana": "SI", "Europe/Zagreb": "HR", "Europe/Bucharest": "RO", "Europe/Athens": "GR", "Europe/Sofia": "BG", "Europe/Moscow": "RU", "Europe/Istanbul": "TR", "America/New_York": "US", "America/Chicago": "US", "America/Denver": "US", "America/Phoenix": "US",
	"America/Los_Angeles": "US", "America/Anchorage": "US", "Pacific/Honolulu": "US", "America/Toronto": "CA", "America/Vancouver": "CA", "America/Winnipeg": "CA", "America/Edmonton": "CA", "America/Halifax": "CA", "America/Sao_Paulo": "BR", "America/Bahia": "BR", "America/Fortaleza": "BR", "America/Manaus": "BR",
	"America/Argentina/Buenos_Aires": "AR", "America/Mexico_City": "MX", "Australia/Sydney": "AU", "Australia/Melbourne": "AU", "Australia/Brisbane": "AU", "Australia/Perth": "AU", "Australia/Adelaide": "AU", "Pacific/Auckland": "NZ", "Asia/Tokyo": "JP"}

// easter is the one of the western churches, or the Orthodox one.
func easter(year int, orthodox bool) time.Time {
	if orthodox { // Meeus, on the Julian calendar: thirteen days behind until 2099
		d := (19*(year%19) + 15) % 30
		e := (2*(year%4) + 4*(year%7) - d + 34) % 7
		n := d + e + 114
		return time.Date(year, time.Month(n/31), n%31+1+13, 0, 0, 0, 0, time.UTC)
	}
	a, b, c := year%19, year/100, year%100
	h := (19*a + b - b/4 - (b-(b+8)/25+1)/3 + 15) % 30
	l := (32 + 2*(b%4) + 2*(c/4) - h - c%4) % 7
	m := (a + 11*h + 22*l) / 451
	n := h + l - 7*m + 114
	return time.Date(year, time.Month(n/31), n%31+1, 0, 0, 0, 0, time.UTC)
}

// holidaysOf gives the holidays of a country in a year, as YYYY-MM-DD.
func holidaysOf(country string, year int) map[string]bool {
	out := map[string]bool{}
	for _, x := range strings.Fields(holidays[country]) {
		var d time.Time
		switch p := strings.Split(x, "/"); {
		case x[0] == 'E', x[0] == 'O':
			n, _ := strconv.Atoi(x[1:])
			d = easter(year, x[0] == 'O').AddDate(0, 0, n)
		case len(p) == 3:
			m, _ := strconv.Atoi(p[0])
			n, _ := strconv.Atoi(p[1])
			day, _ := strconv.Atoi(p[2])
			if d = time.Date(year, time.Month(m), 1, 0, 0, 0, 0, time.UTC); n < 0 {
				d = d.AddDate(0, 1, 0)
			}
			d = d.AddDate(0, 0, (day-int(d.Weekday())+7)%7+7*(n-min(1, max(n, 0))))
		default:
			n, _ := strconv.Atoi(x)
			d = time.Date(year, time.Month(n/100), n%100, 0, 0, 0, 0, time.UTC)
		}
		out[d.Format("2006-01-02")] = true
	}
	return out
}
