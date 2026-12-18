// Petals drift down the RSVP confirmation once, for a few seconds, then the
// canvas removes itself. Nothing plays with motion off or reduced motion.
(() => {
	const root = document.documentElement;
	const reduced = matchMedia("(prefers-reduced-motion: reduce)").matches;
	if (root.dataset.motion === "off" || (reduced && root.dataset.motion !== "on")) return;

	const canvas = document.createElement("canvas");
	canvas.className = "petals";
	canvas.setAttribute("aria-hidden", "true");
	document.body.append(canvas);
	const ctx = canvas.getContext("2d");
	const dpr = Math.min(devicePixelRatio || 1, 2);
	let w, h;
	const resize = () => {
		w = innerWidth;
		h = innerHeight;
		canvas.width = w * dpr;
		canvas.height = h * dpr;
		ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
	};
	resize();
	addEventListener("resize", resize);

	// The palette: the accent, ivory and a pale gold, as on the backdrop. The
	// canvas's CSS color is the accent, resolved for light or dark.
	const accent = getComputedStyle(canvas).color;
	const colors = [accent, accent, "#f6e7c8", "#fbf3e4"];
	const rand = (a, b) => a + Math.random() * (b - a);
	const count = Math.round(Math.min(26, Math.max(14, w / 45)));
	const petals = Array.from({ length: count }, () => ({
		x: rand(0, w),
		y: rand(-h * 0.35, -20),
		size: rand(7, 13),
		fall: rand(45, 85), // px per second
		sway: rand(18, 42), // px side to side
		swaySpeed: rand(0.6, 1.2),
		spin: rand(-1.2, 1.2), // radians per second
		tumble: rand(1.5, 3), // flip speed, which reads as turning in the air
		phase: rand(0, Math.PI * 2),
		angle: rand(0, Math.PI * 2),
		delay: rand(0, 1.4), // seconds before it starts falling
		color: colors[Math.floor(Math.random() * colors.length)],
	}));

	const life = 6.5; // seconds until everything has faded
	const draw = (p, t) => {
		const s = t - p.delay;
		if (s < 0) return;
		const x = p.x + Math.sin(s * p.swaySpeed + p.phase) * p.sway;
		const y = p.y + s * p.fall;
		// Fade in over half a second, out over the last second and a half.
		const alpha = Math.min(1, s / 0.5, (life - t) / 1.5);
		if (alpha <= 0) return;
		ctx.save();
		ctx.globalAlpha = alpha * 0.9;
		ctx.translate(x, y);
		ctx.rotate(p.angle + s * p.spin);
		ctx.scale(1, Math.max(0.15, Math.abs(Math.cos(s * p.tumble + p.phase))));
		// A petal: two arcs meeting in a soft point.
		ctx.beginPath();
		ctx.moveTo(0, -p.size);
		ctx.quadraticCurveTo(p.size * 0.9, -p.size * 0.2, 0, p.size);
		ctx.quadraticCurveTo(-p.size * 0.9, -p.size * 0.2, 0, -p.size);
		ctx.fillStyle = p.color;
		ctx.shadowColor = "rgb(44 27 20 / .12)";
		ctx.shadowBlur = 4;
		ctx.fill();
		ctx.restore();
	};

	let start;
	const frame = (now) => {
		start ??= now;
		const t = (now - start) / 1000;
		ctx.clearRect(0, 0, w, h);
		for (const p of petals) draw(p, t);
		if (t < life) requestAnimationFrame(frame);
		else {
			removeEventListener("resize", resize);
			canvas.remove();
		}
	};
	requestAnimationFrame(frame);
})();
