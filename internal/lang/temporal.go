package lang

import (
	"time"
	_ "time/tzdata"
	"zhex/internal/zhexrt"
)

// The temporal words are a thin adapter over the shared zhexrt runtime: the
// interpreter keeps moment/zone in value, converts to the runtime's named
// types, and maps hard failures back through rtFail. The engine keeps the
// time/tzdata fallback so named zones load without system zoneinfo; native
// programs import it only when they call timezone.load.
func (r *runtime) temporalBuiltin(x *expression, args []value) (value, error) {
	pos := rtPos(x.pos)
	hard := func(fn func() value) (value, error) {
		return rtFail(func() value {
			return fn()
		})
	}
	result := func(err *zhexrt.Error, v value) value {
		if err != nil {
			return value{result: &inputResult{err: fromRT(err)}}
		}
		return value{result: &inputResult{value: v}}
	}
	switch x.text {
	case "date.new":
		return hard(func() value {
			d := zhexrt.DateNew(pos, args[0].number, args[1].number, args[2].number)
			return value{moment: time.Time(d)}
		})
	case "date.parse":
		res := zhexrt.DateParse(pos, args[0].text)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{moment: time.Time(res.Value)}), nil
	case "date.to-string":
		return value{text: zhexrt.DateToString(zhexrt.Date(args[0].moment))}, nil
	case "date.add-days":
		return hard(func() value {
			d := zhexrt.DateAddDays(pos, zhexrt.Date(args[0].moment), args[1].number)
			return value{moment: time.Time(d)}
		})
	case "date.today":
		return value{moment: time.Time(zhexrt.DateAt(r.now(), zhexrt.TimeZoneAt(args[0].zone)))}, nil
	case "time.new":
		return hard(func() value {
			t := zhexrt.TimeNew(pos, args[0].number, args[1].number, args[2].number)
			return value{moment: time.Time(t)}
		})
	case "time.parse":
		res := zhexrt.TimeParse(pos, args[0].text)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{moment: time.Time(res.Value)}), nil
	case "time.to-string":
		return value{text: zhexrt.TimeToString(zhexrt.Time(args[0].moment))}, nil
	case "duration.new":
		return hard(func() value {
			d := zhexrt.DurationNew(pos, args[0].number)
			return value{number: zhexrt.I64(int64(d))}
		})
	case "duration.from-milliseconds":
		return hard(func() value {
			d := zhexrt.DurationFromMilliseconds(pos, args[0].number)
			return value{number: zhexrt.I64(int64(d))}
		})
	case "duration.parse":
		res := zhexrt.DurationParse(pos, args[0].text)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{number: zhexrt.I64(int64(res.Value))}), nil
	case "duration.to-string":
		return value{text: zhexrt.DurationToString(zhexrt.Duration(args[0].number.AsInt64()))}, nil
	case "duration.between":
		return hard(func() value {
			d := zhexrt.DurationBetween(pos, zhexrt.Instant(args[0].moment), zhexrt.Instant(args[1].moment))
			return value{number: zhexrt.I64(int64(d))}
		})
	case "duration.to-milliseconds":
		return value{number: zhexrt.DurationToMilliseconds(zhexrt.Duration(args[0].number.AsInt64()))}, nil
	case "instant.now":
		return value{moment: time.Time(r.now())}, nil
	case "instant.parse":
		res := zhexrt.InstantParse(pos, args[0].text)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{moment: time.Time(res.Value)}), nil
	case "instant.to-string":
		return value{text: zhexrt.InstantToString(zhexrt.Instant(args[0].moment))}, nil
	case "instant.add-duration":
		return hard(func() value {
			i := zhexrt.InstantAddDuration(pos, zhexrt.Instant(args[0].moment), zhexrt.Duration(args[1].number.AsInt64()))
			return value{moment: time.Time(i)}
		})
	case "timezone.load":
		res := zhexrt.TimeZoneLoad(pos, args[0].text)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{zone: res.Value.Location()}), nil
	case "timezone.system":
		res := zhexrt.TimeZoneSystem(pos)
		if res.Err != nil {
			return result(res.Err, value{}), nil
		}
		return result(nil, value{zone: res.Value.Location()}), nil
	case "timezone.name":
		return value{text: zhexrt.TimeZoneName(zhexrt.TimeZoneAt(args[0].zone))}, nil
	case "zoned.new":
		return hard(func() value {
			z := zhexrt.ZonedNew(pos, zhexrt.Date(args[0].moment), zhexrt.Time(args[1].moment), zhexrt.TimeZoneAt(args[2].zone))
			return value{moment: time.Time(z)}
		})
	case "zoned.to-string":
		return value{text: zhexrt.ZonedToString(zhexrt.ZonedDateTime(args[0].moment))}, nil
	case "zoned.instant":
		return value{moment: time.Time(zhexrt.ZonedInstant(zhexrt.ZonedDateTime(args[0].moment)))}, nil
	case "zoned.in-zone":
		return hard(func() value {
			z := zhexrt.ZonedInZone(pos, zhexrt.ZonedDateTime(args[0].moment), zhexrt.TimeZoneAt(args[1].zone))
			return value{moment: time.Time(z)}
		})
	case "zoned.add-days":
		return hard(func() value {
			z := zhexrt.ZonedAddDays(pos, zhexrt.ZonedDateTime(args[0].moment), args[1].number)
			return value{moment: time.Time(z)}
		})
	case "zoned.add-duration":
		return hard(func() value {
			z := zhexrt.ZonedAddDuration(pos, zhexrt.ZonedDateTime(args[0].moment), zhexrt.Duration(args[1].number.AsInt64()))
			return value{moment: time.Time(z)}
		})
	}
	panic("unknown temporal builtin")
}
