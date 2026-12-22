// RSVP polish; every page works without it.
//  - Name search suggests invitations as you type (after 3 letters).
//  - Declining hides that guest's meal and dietary questions.
//  - Plus-ones are added one at a time with "Add a guest", and removable.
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
		for (const g of form.querySelectorAll(".rsvp-guest")) {
			const radios = g.querySelectorAll('input[type=radio]');
			const more = g.querySelector(".if-attending");
			if (!radios.length || !more) continue;
			const sync = () => { more.hidden = g.querySelector('input[value=no]').checked; g.classList.remove("missing"); };
			radios.forEach((r) => r.addEventListener("change", sync));
			sync();
		}
		// Clicking the chosen answer again clears it, back to no answer.
		for (const r of form.querySelectorAll(".rsvp-toggle input")) {
			let was = false;
			r.closest("label").addEventListener("pointerdown", () => { was = r.checked; });
			r.addEventListener("keydown", (e) => { if (e.key === " ") was = r.checked; });
			r.addEventListener("click", () => {
				if (!was) return;
				was = false;
				r.checked = false;
				r.dispatchEvent(new Event("change", { bubbles: true }));
			});
		}
		// Sending needs an answer for everyone; point at whoever is missing.
		form.addEventListener("submit", (e) => {
			const missing = [...form.querySelectorAll(".rsvp-toggle")].filter((t) => !t.querySelector("input:checked"));
			if (!missing.length) return;
			e.preventDefault();
			for (const t of missing) t.closest(".rsvp-guest").classList.add("missing");
			missing[0].scrollIntoView({ block: "center", behavior: "smooth" });
			missing[0].querySelector("input").focus({ preventScroll: true });
		});
		// Plus-ones: blank rows wait behind "Add a guest"; Remove clears a row
		// (a saved plus-one with no name is removed on save) and puts it back.
		const add = form.querySelector(".rsvp-add");
		const rows = [...form.querySelectorAll(".extra-row")];
		if (add && rows.length) {
			const hidden = () => rows.filter((r) => r.hidden);
			const sync = () => { add.hidden = hidden().length === 0; };
			for (const row of rows) {
				const remove = row.querySelector(".rsvp-remove");
				remove.hidden = false;
				remove.addEventListener("click", () => {
					row.querySelectorAll("input:not([type=hidden]), select").forEach((i) => (i.value = ""));
					row.hidden = true;
					sync();
					add.focus();
				});
				if (row.hasAttribute("data-blank")) row.hidden = true;
			}
			add.addEventListener("click", () => {
				const next = hidden()[0];
				if (next) { next.hidden = false; next.querySelector("input:not([type=hidden])").focus(); }
				sync();
			});
			sync();
		}

		// Emails: one field, and a small button for each more.
		const box = form.querySelector(".rsvp-emails"), more = box && box.querySelector(".rsvp-more");
		if (more) {
			const max = Number(box.dataset.max) || 5, hint = more.closest("p");
			const rows = () => [...box.querySelectorAll(".email-row")];
			const sync = () => {
				const all = rows();
				all.forEach((r, i) => { r.querySelector(".rsvp-remove").hidden = all.length === 1; r.querySelector("span").textContent = i ? "Another email" : "Email"; });
				more.hidden = all.length >= max;
			};
			const wire = (row) => row.querySelector(".rsvp-remove").addEventListener("click", () => { row.remove(); sync(); more.hidden || more.focus(); });
			rows().forEach(wire);
			more.addEventListener("click", () => {
				const row = rows()[0].cloneNode(true), input = row.querySelector("input");
				input.value = ""; input.removeAttribute("autocomplete");
				hint.before(row); wire(row); sync(); input.focus();
			});
			sync();
		}
	}
})();
