// Fixed backdrop behind every page.
// Day: leaf shadows with golden sun flecks, slow sunbeams, dust motes glinting
// where they cross a beam. Night: fireflies that wander and blink, over a few
// faint out-of-focus lights. Layers shift at different rates on scroll, for
// depth. Colors come from the page's CSS, so the brown, accent and light/dark
// switch all carry through. Plain WebGL 1, no library.
(() => {
	const canvas = document.querySelector(".garden");
	const gl = canvas && canvas.getContext("webgl", { alpha: false, antialias: false });
	if (!gl) return; // the CSS fallback stays

	const vert = `attribute vec2 p; void main() { gl_Position = vec4(p, 0., 1.); }`;
	// highp: phones often run mediump as 16-bit floats, which collapses the
	// sin-based hash to zero and stacks every firefly in one spot off screen.
	const frag = `#ifdef GL_FRAGMENT_PRECISION_HIGH
precision highp float;
#else
precision mediump float;
#endif
uniform vec2 res;
uniform float t, night, scroll, amp; // amp: day strength for this screen width
uniform vec3 paper, ink, accent;

float hash(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
float noise(vec2 p) {
	vec2 i = floor(p), f = fract(p);
	f = f * f * (3. - 2. * f);
	return mix(mix(hash(i), hash(i + vec2(1, 0)), f.x), mix(hash(i + vec2(0, 1)), hash(i + vec2(1, 1)), f.x), f.y);
}
float fbm(vec2 p) {
	float v = 0., a = .5;
	for (int i = 0; i < 4; i++) { v += a * noise(p); p = p * 2.03 + 17.; a *= .5; }
	return v;
}

// Wandering particle i: position in screen units (height = 1), parallax by depth.
// lift > 1 gathers them toward the top of the screen.
vec2 wander(float i, float aspect, float depth, float lift) {
	vec2 h = vec2(hash(vec2(i, 1.3)), pow(hash(vec2(i, 7.1)), lift));
	vec2 p = h * vec2(aspect, 1.);
	p += .08 * vec2(sin(t * (.11 + .05 * h.x) + i), cos(t * (.09 + .04 * h.y) + i * 1.7));
	p.y -= scroll * depth; // up as the page scrolls down, slower than the content
	p.y = mod(p.y, 1.2) - .1;
	return p;
}

void main() {
	float aspect = res.x / res.y;
	vec2 uv = gl_FragCoord.xy / res.y;
	uv.y = 1. - uv.y; // top-down, so scrolling moves things up
	// Softer behind the text column in the middle.
	float edge = mix(.7, 1., smoothstep(.18, .5, abs(uv.x - aspect * .5) / aspect));

	// ---- day ----
	// Canopy: big soft masses of shade. Within them, small sharp flecks of sun
	// coming through the gaps between leaves, which sway.
	// Sized to the shorter side, so a narrow phone gets as many patches across
	// as a desktop, rather than a sliver of a few big ones.
	float dens = res.y / min(res.x, res.y);
	vec2 lp = uv * 1.5 * dens + vec2(0., scroll * .08);
	vec2 sway = vec2(fbm(lp + t * .03), fbm(lp + 4. - t * .025));
	float canopy = smoothstep(.42, .62, fbm(lp + .9 * sway));
	vec2 hp = uv * 7. * dens + vec2(0., scroll * .3) + 1.2 * sway + t * .02;
	float fleck = smoothstep(.58, .7, fbm(hp)) * canopy;
	vec3 shade = mix(mix(paper, ink, .08), accent, .45);
	vec3 gold = vec3(.98, .84, .56);
	vec3 day = mix(paper, shade, min(1., canopy * edge * amp));
	day = mix(day, gold, min(1., fleck * .6 * edge * amp));

	// Sunbeams from the top right, swaying.
	float d = dot(uv, normalize(vec2(.55, 1.)));
	float beam = .5 + .5 * sin(d * 9. + 1.5 * fbm(vec2(d * 2., t * .05)) + t * .06);
	beam = smoothstep(.55, 1., beam) * smoothstep(1.1, .1, uv.y);
	day = mix(day, vec3(1., .92, .74), beam * .38 * amp);

	// ---- night ----
	vec3 nightc = paper * (1. + .25 * fbm(uv * 1.2 + t * .02));
	// Far bokeh: big, faint, brighter at the rim, slow parallax.
	for (int i = 0; i < 6; i++) {
		float fi = float(i);
		vec2 c = wander(fi + 40., aspect, .04, 1.);
		float r = .07 + .07 * hash(vec2(fi, 3.));
		float dd = length(uv - c);
		float disc = smoothstep(r, r * .8, dd) * (.8 + .2 * smoothstep(r * .4, r, dd));
		vec3 col = mix(vec3(1., .8, .55), accent, step(.6, hash(vec2(fi, 9.))));
		nightc += col * disc * .045;
	}

	// ---- particles: fireflies at night, dust motes in the beams by day ----
	vec3 motes = vec3(0.), flies = vec3(0.);
	for (int i = 0; i < 28; i++) {
		float fi = float(i);
		float depth = .3 + .7 * hash(vec2(fi, 5.));
		vec2 c = wander(fi, aspect, .08 + depth * .17, 1.5);
		float dd = length(uv - c);
		float size = mix(.6, 1.4, depth);
		float core = exp(-pow(dd / (.0035 * size), 2.));
		float halo = exp(-pow(dd / (.022 * size), 2.));
		// Fireflies swell slowly, then rest.
		float blink = pow(max(0., sin(t * (.35 + .25 * hash(vec2(fi, 2.))) + fi * 2.4)), 5.);
		flies += vec3(1., .84, .45) * (core * .9 + halo * .35) * (.15 + .85 * blink) * depth * step(fi, 15.5); // 16 of the 28
		// Motes glint gently and only show in the light.
		float glint = .5 + .5 * sin(t * .8 + fi * 3.1);
		motes += vec3(1., .93, .78) * (core * .7 + halo * .12) * glint * depth;
	}
	day += motes * (beam * 1.6 + fleck * .5) * amp;
	nightc += flies;

	vec3 color = mix(day, nightc, night);
	color += (hash(gl_FragCoord.xy + fract(t)) - .5) / 255.; // against banding
	gl_FragColor = vec4(color, 1.);
}`;

	const prog = gl.createProgram();
	for (const [type, src] of [[gl.VERTEX_SHADER, vert], [gl.FRAGMENT_SHADER, frag]]) {
		const s = gl.createShader(type);
		gl.shaderSource(s, src);
		gl.compileShader(s);
		gl.attachShader(prog, s);
	}
	gl.linkProgram(prog);
	if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;
	gl.useProgram(prog);

	gl.bindBuffer(gl.ARRAY_BUFFER, gl.createBuffer());
	gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);
	gl.enableVertexAttribArray(0);
	gl.vertexAttribPointer(0, 2, gl.FLOAT, false, 0, 0);
	const u = (n) => gl.getUniformLocation(prog, n);
	const U = { res: u("res"), t: u("t"), night: u("night"), scroll: u("scroll"), amp: u("amp"), paper: u("paper"), ink: u("ink"), accent: u("accent") };

	// Under half resolution: the light is meant to be soft, and the upscale
	// softens it further.
	const SCALE = 0.4;
	function resize() {
		canvas.width = Math.max(1, Math.round(canvas.clientWidth * SCALE));
		canvas.height = Math.max(1, Math.round(canvas.clientHeight * SCALE));
		gl.viewport(0, 0, canvas.width, canvas.height);
		gl.uniform2f(U.res, canvas.width, canvas.height);
		// Day light reads stronger on wide screens, where most of the backdrop is
		// open space beside the text, and weaker on phones, where the text
		// column covers it. So: 1.25x at 400px wide down to 0.75x at 1400px.
		gl.uniform1f(U.amp, Math.min(0.6, Math.max(0.5, 0.6 - (canvas.clientWidth - 400) / 10000)));
	}

	// Resolved colors: body background is the paper, body text the ink, and
	// the canvas's own CSS color is the accent.
	const rgb = (css) => (css.match(/[\d.]+/g) || [0, 0, 0]).slice(0, 3).map((v) => v / 255);
	let night = 0;
	function readColors() {
		const body = getComputedStyle(document.body);
		const paper = rgb(body.backgroundColor);
		gl.uniform3fv(U.paper, paper);
		gl.uniform3fv(U.ink, rgb(body.color));
		gl.uniform3fv(U.accent, rgb(getComputedStyle(canvas).color));
		// Switch outright: the page's view transition does the cross-fade, and
		// blending here would draw day light over night paper midway.
		night = 0.2126 * paper[0] + 0.7152 * paper[1] + 0.0722 * paper[2] < 0.5 ? 1 : 0;
	}

	// Still under reduced motion or the motion switch, unless switched back on.
	const reduce = matchMedia("(prefers-reduced-motion: reduce)");
	const root = document.documentElement;
	const moving = () => root.dataset.motion === "on" || (root.dataset.motion !== "off" && !reduce.matches);
	// The clock only advances while moving, so pausing freezes the scene where
	// it is. It starts partway in, which makes a nicer still frame.
	let raf = 0, last = 0, prev = 0, clock = 40, scroll = scrollY / innerHeight;

	function frame(now) {
		raf = 0;
		// The scroll offset eases toward the real one, so the backdrop glides
		// after the page instead of jumping with it. While it's catching up,
		// draw every frame so that stays smooth; otherwise ~30fps is plenty
		// for motion this slow.
		if (prev && moving()) clock += Math.min(now - prev, 100) / 1000;
		prev = now;
		// Paused means no motion at all: the scroll offset freezes too, so the
		// backdrop sits still while the page scrolls over it.
		const target = moving() ? scrollY / innerHeight : scroll;
		const catching = Math.abs(target - scroll) > 0.0005;
		if (catching || now - last >= 33) {
			last = now;
			scroll = catching ? scroll + (target - scroll) * 0.12 : target;
			gl.uniform1f(U.night, night);
			gl.uniform1f(U.t, clock);
			gl.uniform1f(U.scroll, scroll);
			gl.drawArrays(gl.TRIANGLES, 0, 3);
			canvas.classList.add("on");
		}
		if (!document.hidden && (moving() || catching)) raf = requestAnimationFrame(frame);
	}
	// Draw on the next frame regardless of the 30fps gate, e.g. after a recolor while paused.
	const kick = () => { if (!raf) { prev = 0; last = 0; raf = requestAnimationFrame(frame); } };

	resize();
	readColors();
	kick();

	addEventListener("resize", () => { resize(); kick(); });
	addEventListener("scroll", kick, { passive: true }); // redraw on scroll even when still
	document.addEventListener("visibilitychange", kick);
	reduce.addEventListener("change", kick);
	const recolor = () => { readColors(); kick(); };
	matchMedia("(prefers-color-scheme: dark)").addEventListener("change", recolor);
	new MutationObserver(recolor).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-brown", "data-accent", "data-motion"] });
})();
