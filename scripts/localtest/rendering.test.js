const assert = require('node:assert/strict');
const { test } = require('node:test');
const fs = require('node:fs');
const vm = require('node:vm');

// Load the real rendering functions without booting the network or analytics.
const app = {
    performance, document: {
        addEventListener() {},
        createElement() {
            return { get innerHTML() { return this.textContent.replaceAll('&', '&amp;').replaceAll('<', '&lt;'); } };
        }
    }
};
vm.runInNewContext(fs.readFileSync(__dirname + '/../../frontend/app.js', 'utf8').split('\ninit();')[0], app);
const render = fields => app.renderDeliberationRow({ title: 'Test', analysis_data: {}, ...fields });

test('unanimity and bar widths require complete counts', () => {
    for (const vote of [{ pour: 39 }, { pour: 30, contre: 9, abstention: null }, { pour: 30, abstention: 9 }]) {
        const html = render({ vote });
        assert.match(html, /Non renseigné/);
        assert.doesNotMatch(html, /Unanime|Unanimité|width:/);
        assert.equal(app.voteTotal(vote), null);
    }
    assert.match(render({ vote: { pour: 39, contre: 0, abstention: 0 } }), /Unanimité/);
    assert.match(render({ vote: { pour: 30, contre: 10, abstention: 0 } }), /width:25%/);
});

test('distinct limits, counts and actual changes stay distinct on screen', () => {
    const html = render({ multiple_amounts: true, pdf_url: 'https://fixture.invalid/a.pdf', essential_facts: [
        { text: 'Hors AP : 2 401 164 € au maximum', page: 3 },
        { text: 'Sur AP : 4 188 833 € au maximum', page: 3 },
        { text: 'Effectif : 501', page: 4 }
    ] });
    assert.match(html, /<details open/);
    assert.match(html, /2 401 164 € au maximum.*4 188 833 € au maximum.*501.*#page=4/);
    assert.doesNotMatch(html, /hausse|Budget ajusté|Variations budgétaires/);
    const cp = render({ budget_changes: [{ direction: 'BAISSE', scope: 'CP', amount: 200000, period: '2026' }] });
    assert.match(cp, /2026 .*baisse de <strong>200\s000 €<\/strong>/);
});

test('coverage distinguishes motions and retains totals for unknown manifests', () => {
    const c = { partial: true, available_pdfs: 22, expected_pdfs: 27 };
    assert.equal(app.coverageText(c), 'Publication partielle · Documents 22/27');
    c.act_coverage = { deliberations: 20, expected_deliberations: 25, motions: 2, expected_motions: 2 };
    assert.equal(app.coverageText(c), 'Publication partielle · Documents 22/27 · Délibérations 20/25 · Motions 2/2');
});

test('undocumented impacts stay hidden, documented exclusions stay visible', () => {
    const row = impacts => render({ analysis_data: { decision: 'Projet communal', impacts } });
    assert.doesNotMatch(row('Néant'), /Impacts concrets|Néant/);
    assert.match(row('Le tarif des familles reste inchangé.'), /Impacts concrets.*tarif des familles reste inchangé/s);
});

if (process.env.WDC_SIMULATION_DIR) test('private offline projection through the actual site renderer', () => {
    const data = JSON.parse(fs.readFileSync(process.env.WDC_SIMULATION_DIR + '/site.sim.json', 'utf8'));
    const rows = data.councils[0].deliberations;
    assert.equal(rows.length, 12);
    for (const row of rows) {
        const html = render(row);
        for (const fact of row.essential_facts) {
            assert.ok(html.includes(app.escapeHTML(fact.text)), 'missing public fact');
            assert.ok(html.includes('#page=' + fact.page + '"'), 'missing page link');
        }
    }
});
