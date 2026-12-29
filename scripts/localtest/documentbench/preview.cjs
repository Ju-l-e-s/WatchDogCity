// Local HTML rendering with a minimal text-only DOM. Never sends a newsletter.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');
const app = fs.readFileSync(process.argv[2], 'utf8');
const read = path => JSON.parse(fs.readFileSync(path, 'utf8'));
const env = {searchQuery: '', GLOBAL_GLOSSARY: {}, document: {createElement() {
    return {get innerHTML() {
        return this.textContent.replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;');
    }};
}}};
function section(start, end) {
    const a = app.indexOf('function ' + start + '(');
    const b = app.indexOf('function ' + end + '(', a);
    assert(a >= 0 && b > a);
    return app.slice(a, b);
}
vm.runInNewContext(section('escapeRegExp','trapFocus') + section('smartCapitalize','completeCouncils') +
    section('formatBudget','renderCouncilFinanceCard') + section('hasVote','toggleDelib'), env, {timeout: 1000});
const draft = read(process.env.BENCH_PAYLOAD);
const {brief, essential_facts} = read(process.env.BENCH_PREVIEW);
const html = env.renderDeliberationRow({...draft, essential_facts, id:'draft', pdf_url:'https://example.invalid/document.pdf'});
const plain = s => s.replace(/\s/g, ' ');
assert(!('is_substantial' in draft || 'climate_impact' in draft));
assert.equal(draft.analysis_data.impacts, null);
assert(!html.includes('Impacts concrets'));
assert(html.includes(draft.topic_tag));
assert(html.includes('Dépense : ' + env.formatBudget(draft.budget_impact)));
for (const line of [draft.summary, draft.analysis_data.decision,
    draft.analysis_data.contexte, draft.budget_note, ...essential_facts.map(f => f.text)]) {
    assert(plain(html).includes(plain(env.escapeHTML(line))));
}
for (const f of essential_facts) assert(html.includes('#page=' + f.page + '"'));
const advance = draft.critical_facts.some(f => f.id === 'reference');
const qualifier = advance ? 'quart de la référence' : 'Le versement est subordonné à la signature';
const party = draft.title.split(advance ? ' au ' : 'à l’association ')[1];
for (const s of [env.formatBudget(draft.budget_impact), qualifier, party]) {
    for (const dst of [brief, draft.summary, draft.analysis_data.decision]) assert(plain(dst).includes(plain(s)));
}
assert.equal(html.match(/Non renseigné/g)?.length, 2);
assert(html.includes(draft.vote.pour + ' pour'));
fs.writeFileSync(process.env.BENCH_HTML, html, {mode:0o600});

// Standalone local view, with no navigation, scripts or external resources.
const esc = env.escapeHTML;
const packet = read(process.env.BENCH_PACKET);
const page = `<!doctype html>
<html lang="fr"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Brouillon local · ${esc(packet.number)}</title>
<style>
body{font:17px/1.55 system-ui;margin:3rem auto;max-width:45rem;padding:0 1rem;color:#153646}
h1,h2{line-height:1.2}h2{font-size:1.2rem;margin-top:2rem}small{color:#476171}
aside{background:#ffefd6;padding:1rem;color:#694311}details{border-top:1px solid #d5dfdf;padding:.7rem 0}
summary{cursor:pointer}blockquote{margin:.5rem 1rem;color:#345765}code{overflow-wrap:anywhere}
</style>
<main><small>Étude locale · Délibération ${esc(packet.number)}</small>
<h1>${esc(draft.title)}</h1>
<aside>Brouillon sans revue documentaire finale. Publication et envoi bloqués.</aside>
<h2>Résumé</h2><p>${esc(draft.summary)}</p>
<h2>Décision et imputation</h2><p>${esc(draft.analysis_data.decision)} ${esc(draft.analysis_data.impacts)}</p>
<h2>Brève simulée</h2><p>${esc(brief)}</p>
<h2>Faits et preuves</h2>
${essential_facts.map(f => `<details><summary>${esc(f.text)} <small>· p. ${f.page}</small></summary><blockquote>${esc(f.passage)}</blockquote></details>`).join('')}
<p>Le brouillon laisse ouverts ${advance ? 'le montant annuel définitif et le calendrier détaillé' : 'le mode de versement et son échéance'}. Il ne constate aucun transfert effectif.</p>
<small>Empreinte SHA-256 du PDF lu<br><code>${esc(packet.sha256)}</code></small></main></html>`;
fs.writeFileSync(process.env.BENCH_HTML.replace(/html$/, 'fiche.html'), page, {mode:0o600});
