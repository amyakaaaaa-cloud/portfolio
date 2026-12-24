// Plays STEPS of a Demonstration by itself until the visitor takes over.
// A step: at — a CSS selector, text — what the element contains, look — point without a click, type — the text to type in, wait — the pause after, ms.
// The page around hears "ready" once the interface is up and "stopped" when the show is over or taken over.
{
const tell = m => parent.postMessage(m, "*");
const sleep = ms => new Promise(r => setTimeout(r, ms));
const find = s => [...document.querySelectorAll(s.at)].find(e => !s.text || e.textContent.includes(s.text));
const until = async s => { for (let i = 0; i < 40; i++) { const e = find(s); if (e) return e; await sleep(50); } };
let playing = false;

// reveal scrolls e into view; scrollIntoView could also move the page around, away from what the visitor reads.
const reveal = e => {
	let moved = false;
	for (let p = e.parentElement; p; p = p.parentElement) {
		const root = p === document.scrollingElement;
		if (p.scrollHeight <= p.clientHeight || !root && !/auto|scroll/.test(getComputedStyle(p).overflowY)) continue;
		const r = e.getBoundingClientRect(), top = root ? 0 : p.getBoundingClientRect().top;
		if (r.top >= top && r.bottom <= top + p.clientHeight) continue;
		p.scrollBy({top: r.top + r.height / 2 - top - p.clientHeight / 2, behavior: "smooth"});
		moved = true;
	}
	return moved;
};

const stop = () => { // the last screen stays
	if (!playing) return;
	playing = false;
	hand.remove();
	HTMLElement.prototype.focus = focus;
	tell("stopped");
};
const focus = HTMLElement.prototype.focus;

const hand = document.createElement("div");
hand.ariaHidden = "true";
hand.style.cssText = "position:fixed;z-index:9999;left:0;top:0;pointer-events:none;transition:transform .8s cubic-bezier(.3,0,.2,1);transform:translate(60vw,60vh)";
hand.innerHTML = '<svg width="34" height="34" viewBox="0 0 24 24"><path d="M4 2l15 11-6.6 1.1L9 20.5z" fill="#111" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/></svg>';

const play = async () => {
	playing = true;
	HTMLElement.prototype.focus = () => {}; // a window opened by the show must not pull the focus out of the page around
	document.documentElement.append(hand); // not in body: a Demonstration may replace it
	for (const e of ["pointerdown", "keydown"]) addEventListener(e, ev => ev.isTrusted && stop(), true);
	await sleep(900);
	for (const s of STEPS) {
		const e = playing && await until(s);
		if (!playing) return;
		if (!e) { console.error("show: nothing at", s.at, s.text || ""); break; }
		if (reveal(e)) await sleep(600);
		const r = e.getBoundingClientRect();
		hand.style.transform = `translate(${r.left + Math.min(r.width / 2, 160)}px,${r.top + r.height / 2}px)`;
		await sleep(900);
		if (!playing) return;
		if (!s.look) {
			hand.firstChild.animate({scale: [1, .75, 1]}, 220);
			e.click();
		}
		for (const c of s.type || "") {
			if (!playing) return;
			e.value += c;
			e.dispatchEvent(new Event("input", {bubbles: true}));
			await sleep(38);
		}
		await sleep(s.wait);
	}
	stop();
};

(async () => {
	if (!await until(STEPS[0])) return; // the interface is broken: the page around keeps its Pictures
	await new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r))); // painted, so no blank screen flashes
	tell("ready");
	if (!matchMedia("(prefers-reduced-motion:reduce)").matches) play();
})();
}
