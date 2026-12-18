// Backdrop behind the home page hero. Light mode: dappled sunlight through
// leaves. Dark mode: soft out-of-focus lights, like a garden reception at night.
// Colours come from the page's CSS, so the brown, accent and light/dark switch
// all carry through. Plain WebGL 1, no library.
(() => {
	const canvas = document.querySelector(".garden");
	const gl = canvas && canvas.getContext("webgl", { alpha: false, antialias: false, premultipliedAlpha: false });
	if (!gl) return; // the CSS fallback gradient stays

	const vert = `attribute vec2 p; void main() { gl_Position = vec4(p, 0., 1.); }`;
	const frag = `precision mediump float;
uniform vec2 res; uniform float t, night;
uniform vec3 paper, accent;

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

void main() {
	vec2 uv = gl_FragCoord.xy / res.y;

	// Day: leaf shadows, domain-warped so the patches drift and sway.
	vec2 q = uv * 2.2 + vec2(t * .015, -t * .01);
	vec2 w = vec2(fbm(q + t * .03), fbm(q + 5.2 - t * .025));
	float leaves = fbm(q + 1.6 * w);
	float sun = smoothstep(.5, .78, leaves);
	float shade = smoothstep(.42, .2, leaves);
	vec3 warm = vec3(1., .93, .8);
	vec3 day = mix(paper, warm, sun * .55);
	day = mix(day, accent, shade * .22);

	// Night: a few drifting glows over a faint haze.
	vec3 nightc = paper + accent * .05 * fbm(uv * 1.5 + t * .02);
	for (int i = 0; i < 9; i++) {
		float fi = float(i);
		vec2 c = vec2(fract(.13 + fi * .318 + t * .004 * (1. + fi * .1)) * res.x / res.y,
			.25 + .65 * fract(fi * .618) + .04 * sin(t * .15 + fi * 2.));
		float r = .035 + .045 * fract(fi * .437);
		float glow = exp(-pow(length(uv - c) / r, 2.)) * (.7 + .3 * sin(t * (.5 + fi * .07) + fi));
		vec3 col = mix(vec3(1., .78, .5), accent, step(.7, fract(fi * .29)));
		nightc += col * glow * .35;
	}

	vec3 color = mix(day, nightc, night);
	// Grain against banding.
	color += (hash(gl_FragCoord.xy + t) - .5) / 255.;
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
	const uRes = u("res"), uT = u("t"), uNight = u("night"), uPaper = u("paper"), uAccent = u("accent");

	// Soft by design, so render at a fraction of the size and let CSS scale it.
	const SCALE = 0.35;
	function resize() {
		canvas.width = Math.max(1, Math.round(canvas.clientWidth * SCALE));
		canvas.height = Math.max(1, Math.round(canvas.clientHeight * SCALE));
		gl.viewport(0, 0, canvas.width, canvas.height);
		gl.uniform2f(uRes, canvas.width, canvas.height);
	}

	// Resolved colours: the canvas's CSS colour is the accent, the body's
	// background is the paper.
	const rgb = (css) => (css.match(/[\d.]+/g) || [0, 0, 0]).slice(0, 3).map((v) => v / 255);
	let night = 0, nightTarget = 0;
	function readColors() {
		const paper = rgb(getComputedStyle(document.body).backgroundColor);
		gl.uniform3fv(uPaper, paper);
		gl.uniform3fv(uAccent, rgb(getComputedStyle(canvas).color));
		nightTarget = 0.2126 * paper[0] + 0.7152 * paper[1] + 0.0722 * paper[2] < 0.5 ? 1 : 0;
	}

	const still = matchMedia("(prefers-reduced-motion: reduce)");
	let visible = true, raf = 0, last = 0;
	const start = performance.now();

	function frame(now) {
		raf = 0;
		if (now - last >= 33) { // ~30fps is plenty for motion this slow
			last = now;
			night += (nightTarget - night) * 0.08;
			if (Math.abs(nightTarget - night) < 0.001) night = nightTarget;
			gl.uniform1f(uNight, night);
			gl.uniform1f(uT, still.matches ? 40 : (now - start) / 1000);
			gl.drawArrays(gl.TRIANGLES, 0, 3);
			canvas.classList.add("on");
		}
		if (visible && !document.hidden && (!still.matches || night !== nightTarget)) raf = requestAnimationFrame(frame);
	}
	const kick = () => { if (!raf) raf = requestAnimationFrame(frame); };

	resize();
	readColors();
	night = nightTarget;
	kick();

	new ResizeObserver(() => { resize(); kick(); }).observe(canvas);
	new IntersectionObserver(([e]) => { visible = e.isIntersecting; kick(); }).observe(canvas);
	document.addEventListener("visibilitychange", kick);
	still.addEventListener("change", kick);
	const recolor = () => { readColors(); kick(); };
	matchMedia("(prefers-color-scheme: dark)").addEventListener("change", recolor);
	new MutationObserver(recolor).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "data-brown", "data-accent"] });
})();
