package ledger_test

import (
	"math"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/unmango/game/ledger"
	"github.com/unmango/game/num"
)

var _ = Describe("Ledger", func() {
	var (
		dir string
		l   *ledger.Ledger
		now = time.Date(2026, 12, 25, 7, 0, 0, 123, time.UTC)
	)

	open := func() *ledger.Ledger {
		GinkgoHelper()
		l, err := ledger.Open(dir)
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = l.Close() })
		return l
	}
	events := func(l *ledger.Ledger) (got []ledger.Event) {
		GinkgoHelper()
		for e, err := range l.Events() {
			Expect(err).NotTo(HaveOccurred())
			got = append(got, e)
		}
		return got
	}
	event := func(path string, delta float64) ledger.Event {
		return ledger.Event{Path: path, Time: now, Delta: num.FromFloat(delta)}
	}

	BeforeEach(func() {
		dir = filepath.Join(GinkgoT().TempDir(), "data")
		l = open()
	})

	It("folds to zero with no events", func() {
		Expect(l.Fold("character/strength")).To(Equal(num.Zero()))
		Expect(events(l)).To(BeEmpty())
	})

	It("folds the deltas at each path", func() {
		Expect(l.Append(event("character/strength", 2))).To(Succeed())
		Expect(l.Append(event("character/agility", 5))).To(Succeed())
		Expect(l.Append(event("character/strength", 3))).To(Succeed())
		Expect(l.Fold("character/strength").Float64()).To(Equal(5.0))
		Expect(l.Fold("character/agility").Float64()).To(Equal(5.0))
	})

	It("yields events in append order", func() {
		a, b := event("a", 1), event("b", 1.5e300)
		Expect(l.Append(a)).To(Succeed())
		Expect(l.Append(b)).To(Succeed())
		Expect(events(l)).To(Equal([]ledger.Event{a, b}))
	})

	It("keeps events across a restart", func() {
		a, b := event("a", 1), event("a", 2)
		Expect(l.Append(a)).To(Succeed())
		Expect(l.Append(b)).To(Succeed())
		Expect(l.Close()).To(Succeed())

		l = open()
		Expect(l.Fold("a").Float64()).To(Equal(3.0))
		Expect(events(l)).To(Equal([]ledger.Event{a, b}))
	})

	It("drops an append that a crash cut short", func() {
		Expect(l.Append(event("a", 1))).To(Succeed())
		Expect(l.Close()).To(Succeed())
		f, err := os.OpenFile(filepath.Join(dir, ledger.FileName), os.O_APPEND|os.O_WRONLY, 0)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.WriteString(`{"path":"a","time":"2026-12-25T07:00:00Z","mant`)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.Close()).To(Succeed())

		l = open()
		Expect(l.Append(event("a", 2))).To(Succeed())
		Expect(l.Fold("a").Float64()).To(Equal(3.0))
		Expect(events(l)).To(HaveLen(2))
	})

	It("refuses to open a ledger with a damaged event", func() {
		Expect(l.Append(event("a", 1))).To(Succeed())
		Expect(l.Close()).To(Succeed())
		path := filepath.Join(dir, ledger.FileName)
		Expect(os.WriteFile(path, []byte("not an event\n"), 0o600)).To(Succeed())

		_, err := ledger.Open(dir)
		Expect(err).To(MatchError(ContainSubstring("event at byte 0")))
	})

	DescribeTable("rejects an event",
		func(e ledger.Event) {
			Expect(l.Append(e)).To(MatchError(ledger.ErrInvalid))
			Expect(events(l)).To(BeEmpty())
		},
		Entry("with no path", ledger.Event{Time: now, Delta: num.One()}),
		Entry("with a path that is not UTF-8", ledger.Event{Path: "a\xff", Time: now, Delta: num.One()}),
		Entry("with no time", ledger.Event{Path: "a", Delta: num.One()}),
		Entry("with a zero delta", ledger.Event{Path: "a", Time: now}),
		Entry("with a negative delta", ledger.Event{Path: "a", Time: now, Delta: num.FromInt(-1)}),
		Entry("with an infinite delta", ledger.Event{Path: "a", Time: now, Delta: num.Number{Mantissa: math.Inf(1)}}),
		Entry("with a delta that is not a number", ledger.Event{Path: "a", Time: now, Delta: num.Number{Mantissa: math.NaN()}}),
	)
})
