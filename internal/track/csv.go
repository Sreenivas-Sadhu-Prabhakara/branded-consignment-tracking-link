package track

import (
	"encoding/csv"
	"io"
	"strconv"
	"strings"
	"time"
)

// WriteCSV writes the consignment register, one row per consignment, for the
// accountant or a spreadsheet. Cells that a spreadsheet would run as a
// formula are prefixed with an apostrophe.
func (b *Book) WriteCSV(w io.Writer, now time.Time) error {
	m := b.Settings.Market
	out := csv.NewWriter(w)
	header := []string{
		"LR number", "Booked", "Status", "Consignor", "Consignor GSTIN/TIN", "Consignee", "Consignee GSTIN/TIN",
		"Origin", "Destination", "Vehicle", "Driver", "Goods", "Packages", "Weight kg", "Tax payable by",
		"E-way bill", "BIR DR number", "Invoice", "Promised by", "Expected", "Delivered on", "Last update", "Cancel reason",
	}
	if err := out.Write(header); err != nil {
		return err
	}
	for _, c := range b.Consignments {
		eta := EstimateDelivery(c, m, now, b.Settings.KmPerDay)
		status := c.Current().Label()
		if c.Cancelled {
			status = "Cancelled"
		}
		row := []string{
			c.Number, DateOf(c.BookedAt, m), status, c.Consignor.Name, c.Consignor.TaxID, c.Consignee.Name, c.Consignee.TaxID,
			c.Origin, c.Destination, c.Vehicle, c.DriverName, c.Goods, strconv.Itoa(c.Packages), strconv.Itoa(c.WeightKg), c.TaxPayer,
			c.EWayBill, c.DRNumber, c.InvoiceRef, c.PromisedBy, eta.Date, eta.DeliveredOn,
			c.Last().At.In(m.Zone()).Format("2006-01-02 15:04"), c.CancelReason,
		}
		for i := range row {
			row[i] = safeCell(row[i])
		}
		if err := out.Write(row); err != nil {
			return err
		}
	}
	out.Flush()
	return out.Error()
}

func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}
