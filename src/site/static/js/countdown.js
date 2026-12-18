// Keeps the hero's "N days to go" current: the server renders it, this
// recounts in the wedding's time zone after midnight there, or when the tab
// comes back after a while. Same wording as countdown() in site.go.
(() => {
	const el = document.querySelector(".countdown[data-until]");
	if (!el) return;
	const [y, m, d] = el.dataset.until.split("-").map(Number);
	const today = () => {
		// Today's date where the wedding is, whatever the visitor's clock says.
		const parts = new Intl.DateTimeFormat("en-US", { timeZone: el.dataset.tz, year: "numeric", month: "numeric", day: "numeric" })
			.formatToParts(new Date());
		const get = (t) => Number(parts.find((p) => p.type === t).value);
		return Date.UTC(get("year"), get("month") - 1, get("day"));
	};
	const update = () => {
		const n = Math.round((Date.UTC(y, m - 1, d) - today()) / 864e5);
		if (n < 0) return void (el.hidden = true);
		el.textContent = n === 0 ? "Today's the day" : n === 1 ? "Tomorrow" : `${n.toLocaleString("en-US")} days to go`;
	};
	update();
	// Checking each minute is plenty for a count of days, and nearly free.
	setInterval(update, 60e3);
	document.addEventListener("visibilitychange", () => document.hidden || update());
})();
