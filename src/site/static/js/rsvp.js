// RSVP polish; every page works without it.
//  - Name search suggests invitations as you type (after 3 letters).
//  - Declining hides that guest's meal and dietary questions.
//  - Open-seat rows show one at a time, with "Add another guest".
(() => {
	const q = document.getElementById("q");
	const list = document.getElementById("suggestions");
	if (q && list) {
		let timer, active = -1, last = "", items = [];
		const close = () => { list.hidden = true; q.setAttribute("aria-expanded", "false"); active = -1; };
		const mark = (i) => {
			active = i;
			[...list.children].forEach((li, n) => li.setAttribute("aria-selected", n === i ? "true" : "false"));
			if (i >= 0) q.setAttribute("aria-activedescendant", list.children[i].id); else q.removeAttribute("aria-activedescendant");
		};
		const show = (results) => {
			items = results;
			list.replaceChildren(...results.map((r, i) => {
				const li = document.createElement("li");
				li.id = "s" + i;
				li.setAttribute("role", "option");
				const a = document.createElement("a");
				a.href = r.url;
				a.tabIndex = -1;
				a.textContent = r.name;
				if (r.place) {
					const p = document.createElement("span");
					p.className = "muted";
					p.textContent = " · " + r.place;
					a.append(p);
				}
				li.append(a);
				return li;
			}));
			const open = results.length > 0;
			list.hidden = !open;
			q.setAttribute("aria-expanded", String(open));
			mark(-1);
		};
		q.addEventListener("input", () => {
			clearTimeout(timer);
			const v = q.value.trim();
			if (v.length < 3) { close(); return; }
			timer = setTimeout(async () => {
				if (v === last) return;
				last = v;
				try {
					const res = await fetch("/rsvp/search?q=" + encodeURIComponent(v), { headers: { Accept: "application/json" } });
					if (res.ok && q.value.trim() === v) show(await res.json());
				} catch { /* the Search button still works */ }
			}, 180);
		});
		q.addEventListener("keydown", (e) => {
			if (list.hidden) return;
			if (e.key === "ArrowDown") { e.preventDefault(); mark(Math.min(active + 1, items.length - 1)); }
			else if (e.key === "ArrowUp") { e.preventDefault(); mark(Math.max(active - 1, -1)); }
			else if (e.key === "Enter" && active >= 0) { e.preventDefault(); location.href = items[active].url; }
			else if (e.key === "Escape") close();
		});
		q.addEventListener("blur", () => setTimeout(close, 150)); // let a tap on a suggestion land first
	}

	const form = document.querySelector(".rsvp-form");
	if (form) {
		for (const g of form.querySelectorAll("fieldset.guest")) {
			const radios = g.querySelectorAll('input[type=radio]');
			const more = g.querySelector(".if-attending");
			if (!radios.length || !more) continue;
			const sync = () => { more.hidden = g.querySelector('input[value=no]').checked; };
			radios.forEach((r) => r.addEventListener("change", sync));
			sync();
		}
		const rows = [...form.querySelectorAll(".extra-row[data-later]")];
		const add = form.querySelector(".add-guest");
		if (rows.length && add) {
			rows.forEach((r) => (r.hidden = true));
			add.hidden = false;
			add.addEventListener("click", () => {
				const next = rows.shift();
				if (next) { next.hidden = false; next.querySelector("input:not([type=hidden])").focus(); }
				if (!rows.length) add.hidden = true;
			});
		}
	}
})();
