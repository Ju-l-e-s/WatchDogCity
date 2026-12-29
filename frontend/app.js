console.log("🚀 L'Observatoire Citoyen : Initialisation...");
let searchTimeout, allCouncils = [], visibleCouncilsCount = 2, searchQuery = "", selectedTopics = [];
const GLOBAL_GLOSSARY = {
    CCAS: "Centre Communal d'Action Sociale",
    ZAC: "Zone d'Aménagement Concerté",
    PLU: "Plan Local d'Urbanisme",
    EPCI: "Établissement Public de Coopération Intercommunale",
    DSP: "Délégation de Service Public",
    AFL: "Agence France Locale",
    CREPAQ: "Centre de Ressources d'Écologie Pédagogique en Nouvelle-Aquitaine",
    BM: "Bordeaux Métropole",
    ALSH: "Accueil de Loisirs Sans Hébergement",
    PADD: "Projet d'Aménagement et de Développement Durable",
    SCOT: "Schéma de Cohérence Territoriale",
    CLSPD: "Conseil Local de Sécurité et de Prévention de la Délinquance",
    ERP: "Établissement Recevant du Public",
    QPV: "Quartier Prioritaire de la Politique de la Ville",
    AAP: "Appel à Projets",
    AMI: "Appel à Manifestation d'Intérêt",
    SIAE: "Structure de l'Insertion par l'Activité Économique",
    SIAL: "Système d'Information pour l'Accueil et le Logement"
};
const COLORS = {
    'Éducation': '#3b82f6',     // Blue 500
    'Culture': '#f59e0b',       // Amber 500
    'Administration': '#94a3b8', // Slate 400
    'Social': '#6366f1',        // Indigo 500
    'Budget': '#8b5cf6',        // Violet 500
    'Environnement': '#10b981',  // Emerald 500
    'Urbanisme': '#f97316',     // Orange 500
    'Sécurité': '#ef4444',      // Red 500
    'Sport': '#ec4899',         // Pink 500
    'Mobilité': '#06b6d4',      // Cyan 500
    'Autres': '#cbd5e1'
};
const loadStartTime = performance.now();
const scrollDepthTracked = {25: false, 50: false, 75: false, 100: false};

function phCapture(eventName, props = {}) {
  try {
    if (window.phReady && window.ph) {
      window.ph.capture(eventName, props);
    }
  } catch(e) { /* fail silently */ }
}

function escapeRegExp(e) { return e.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") }
function escapeHTML(e) { if (!e) return ""; const t = document.createElement("div"); return t.textContent = e, t.innerHTML }
let lastFocusedElement = null;
function trapFocus(e){const t='a[href], button:not([disabled]), textarea:not([disabled]), input:not([disabled]), select:not([disabled]), [tabindex]:not([tabindex="-1"])',n=e.querySelectorAll(t),s=n[0],a=n[n.length-1];s&&a&&e.addEventListener('keydown',function(e){if(e.key==='Tab'){if(e.shiftKey){if(document.activeElement===s){e.preventDefault();a.focus()}}else{if(document.activeElement===a){e.preventDefault();s.focus()}}}})}
function toggleAboutModal(e) { if (e) { lastFocusedElement = document.activeElement; phCapture('modal_opened', {modal: 'about'}); } const t = document.getElementById("about-modal"), n = document.getElementById("about-modal-body"), s = document.getElementById("about-scroll-indicator"); t.classList.toggle("hidden", !e), document.body.classList.toggle("modal-open", e), e&&trapFocus(t), e && n && s && (n.scrollTop = 0, s.style.opacity = "1", n.dataset.hasScrollListener || (n.addEventListener("scroll", () => { console.log("Scroll About:", n.scrollTop); if (n.scrollTop > 10) { s.style.opacity = "0"; s.style.pointerEvents = "none"; } else { s.style.opacity = "1"; s.style.pointerEvents = "auto"; } }, { passive: true }), n.dataset.hasScrollListener = "true")); if (!e && lastFocusedElement) { lastFocusedElement.focus(); lastFocusedElement = null; } }
function toggleTeamModal(e) { if (e) { lastFocusedElement = document.activeElement; phCapture('modal_opened', {modal: 'team'}); } const t = document.getElementById("team-modal"), n = document.getElementById("team-modal-body"), s = document.getElementById("team-scroll-indicator"); t.classList.toggle("hidden", !e), document.body.classList.toggle("modal-open", e), e&&trapFocus(t), e && n && s && (n.scrollTop = 0, s.style.opacity = "1", n.dataset.hasScrollListener || (n.addEventListener("scroll", () => { n.scrollTop > 50 ? s.style.opacity = "0" : s.style.opacity = "1" }), n.dataset.hasScrollListener = "true")); if (!e && lastFocusedElement) { lastFocusedElement.focus(); lastFocusedElement = null; } }
function toggleContactModal(e) { if (e) { lastFocusedElement = document.activeElement; phCapture('modal_opened', {modal: 'contact'}); } const t=document.getElementById("contact-modal"); t.classList.toggle("hidden", !e), document.body.classList.toggle("modal-open", e), e&&trapFocus(t); if (!e && lastFocusedElement) { lastFocusedElement.focus(); lastFocusedElement = null; } }
function toggleMobileMenu(e) { if (e) lastFocusedElement = document.activeElement; document.getElementById("mobile-menu").classList.toggle("hidden", !e), document.body.classList.toggle("modal-open", e), e ? setTimeout(() => { document.getElementById("mobile-search-input")?.focus() }, 100) : (document.getElementById("mobile-search-input")?.blur(), lastFocusedElement && (lastFocusedElement.focus(), lastFocusedElement = null)) }
function smartCapitalize(e) { if (!e) return ""; return e.split(" ").map((e, t) => { if (e.length > 1 && e === e.toUpperCase() && !/^[0-9]+$/.test(e)) return e; const n = e.toLowerCase(); return 0 === t ? n.charAt(0).toUpperCase() + n.slice(1) : n }).join(" ") }
function applyAcronyms(e, t) { const n = { ...GLOBAL_GLOSSARY, ...t || {} }; if (0 === Object.keys(n).length) return e; let s = e; return Object.keys(n).sort((e, t) => t.length - e.length).forEach(e => { const t = escapeHTML(n[e]), a = new RegExp(`\\b${e}\\b`, "g"); s = s.replace(a, `<abbr title="${t}" class="cursor-help border-b border-dotted border-brand-300 decoration-brand-300 decoration-2 underline-offset-4" tabindex="0">${e}</abbr>`) }), s }
function highlightText(e, t, n = null) { let s = escapeHTML(e); if (n && (s = applyAcronyms(s, n)), !t) return s; const a = escapeRegExp(escapeHTML(t)), r = new RegExp(`(${a})`, "gi"); return s.split(/(<[^>]+>)/g).map(e => e.startsWith("<") ? e : e.replace(r, '<mark class="bg-brand-100 text-brand-700 font-bold px-0.5 rounded">$1</mark>')).join("") }

function completeCouncils() {
    return allCouncils.filter(c => !c.partial);
}

function coverageText(c) {
    if (!c.expected_pdfs) return "";
    const count = Number(c.available_pdfs);
    const status = c.partial ? "Publication partielle" : "Séance complète";
    const documents = `${status} · Documents ${count}/${Number(c.expected_pdfs)}`;
    const a = c.act_coverage;
    if (!a) return documents;
    return `${documents} · Délibérations ${Number(a.deliberations)}/${Number(a.expected_deliberations)} · Motions ${Number(a.motions)}/${Number(a.expected_motions)}`;
}

async function init() {
    console.log("🔍 Chargement des données...");
    try {
        const e = await fetch(`./data.json?v=${new Date().getTime()}`);
        if (!e.ok) { throw new Error(`HTTP Error: ${e.status}`) }
        const t = await e.json();
        console.log("✅ Données reçues:", t);

        if (t.next_council_date) {
            const e = document.getElementById("next-council-date");
            if(e) e.textContent = t.next_council_date;
            const n = document.getElementById("next-council-block");
            if(n) n.classList.remove("hidden");
        }

        allCouncils = (t.councils || []).filter(c => !c.category || c.category === "Conseil municipal").sort((e, t) => t.date.localeCompare(e.date));

        console.log("📊 Nombre de conseils:", allCouncils.length);

        phCapture('data_loaded', {
          council_count: completeCouncils().length,
          deliberation_count: completeCouncils().reduce((a, c) => a + (c.deliberations?.length || 0), 0),
          load_time_ms: Math.round(performance.now() - loadStartTime)
        });
        phCapture('page_viewed', {view: 'timeline'});

        updateStats();
        renderTopicDropdown();
        render();
        if (window.location.hash && window.location.hash.startsWith('#delib-')) {
            const id = window.location.hash.substring(7);
            if (!document.querySelector(`[data-delib-id="${id}"]`)) {
                visibleCouncilsCount = 999;
                render();
            }
            setTimeout(() => scrollToAndOpenDelib(id), 100);
        }
    } catch (e) {
        console.error("❌ Erreur Init:", e);
        const httpStatus = e.message.startsWith('HTTP Error:') ? parseInt(e.message.split(':')[1].trim()) : 0;
        phCapture('data_load_failed', {error: e.message, status: httpStatus});
    } finally {
        const loader = document.getElementById("global-loader");
        if (loader) {
            loader.style.opacity = "0";
            loader.style.pointerEvents = "none";
            setTimeout(() => loader.remove(), 500);
        }
    }
}

function getBudgetData() {
    let primitifDelib = null;
    let primitifDate = '';
    
    // Use the most recent published primitive budget, with its council date.
    completeCouncils().forEach(c => {
        (c.deliberations || []).forEach(d => {
            const titleUpper = (d.title || "").toUpperCase();
            const breakdown = d.budget_breakdown;
            if (breakdown?.length && titleUpper.includes("VOTE") && titleUpper.includes("BUDGET PRIMITIF") && c.date > primitifDate) {
                primitifDelib = { ...d, council_date: c.date };
                primitifDate = c.date;
            }
        });
    });

    let totalBudget = 0;
    const categories = {};
    const otherFinancialDelibs = [];
    const adjustments = [];

    // 2. Traiter le Budget Primitif s'il existe
    if (primitifDelib) {
        (primitifDelib.budget_breakdown || []).forEach(item => {
            if (!item.amount || item.amount <= 0) return;
            totalBudget += item.amount;
            const theme = item.topic_tag || 'Administration';
            categories[theme] = (categories[theme] || 0) + item.amount;
        });
    }

    const ADJUSTMENT_KEYWORDS = [
        "SUPPLÉMENTAIRE", "AFFECTATION DES RÉSULTATS", "CFU", 
        "FINANCIER UNIQUE", "MUTUALISATION", "NIVEAUX DE SERVICES", "AP/CP"
    ];

    // 3. Classer les autres délibérations financières
    completeCouncils().forEach(c => {
        (c.deliberations || []).forEach(d => {
            if (primitifDelib && d.id === primitifDelib.id) return;
            
            const titleUpper = (d.title || "").toUpperCase();
            const impact = d.budget_impact || 0;
            const hasBreakdown = d.budget_breakdown && d.budget_breakdown.length > 0;
            
            if (impact > 0 || hasBreakdown || d.multiple_amounts) {
                const isAdj = ADJUSTMENT_KEYWORDS.some(kw => titleUpper.includes(kw));
                if (isAdj && !d.multiple_amounts) {
                    adjustments.push({
                        title: d.title,
                        amount: impact || d.budget_breakdown.reduce((sum, item) => sum + (item.amount || 0), 0),
                        date: c.date,
                        pdf: d.pdf_url
                    });
                } else {
                    otherFinancialDelibs.push({
                        ...d,
                        council_date: c.date
                    });
                }
            }
        });
    });

    return {
        primitifDelib,
        totalBudget,
        categories,
        otherFinancialDelibs,
        adjustments
    };
}

function renderDashboard() {
    const container = document.getElementById('global-dashboard');
    if (!container) return;

    const budgetData = getBudgetData();
    const totalBudget = budgetData.totalBudget;
    const categories = budgetData.categories;
    const expensesOnly = budgetData.primitifDelib?.budget_breakdown?.every(item => /^(Dépenses\b|Remboursement du capital de la dette)/i.test(item.label || ''));
    const budgetLabel = expensesOnly ? 'Dépenses prévues' : 'Montants ventilés';

    if (totalBudget === 0) { container.classList.add('hidden'); return; }
    container.classList.remove('hidden');

    const sortedCats = Object.entries(categories).sort((a, b) => b[1] - a[1]);
    
    let ribbonHtml = '<div class="ribbon-bar flex h-3 bg-slate-100 rounded-full overflow-hidden mb-4 shadow-inner" role="progressbar" aria-label="Répartition du budget">';
    sortedCats.forEach(([name, val]) => {
        const pct = totalBudget > 0 ? (val / totalBudget * 100).toFixed(1) : 0;
        const color = COLORS[name] || COLORS['Autres'];
        ribbonHtml += `<div class="ribbon-segment" style="width: ${pct}%; background: ${color}" title="${name}: ${pct}%"><span class="sr-only">${name} : ${pct}%</span></div>`;
    });
    ribbonHtml += '</div>';

    let legendHtml = '<div class="flex flex-wrap gap-6 mb-8 p-6 bg-white rounded-2xl border border-slate-100 shadow-micro">';
    sortedCats.forEach(([name, val]) => {
        const color = COLORS[name] || COLORS['Autres'];
        legendHtml += `
            <div class="flex items-center gap-2.5">
                <span style="width: 14px; height: 14px; border-radius: 4px; background: ${color}; display: block; box-shadow: 0 1px 2px rgba(0,0,0,0.1);"></span>
                <span class="text-xs font-bold text-slate-600 uppercase tracking-wider">${name}</span>
            </div>`;
    });
    legendHtml += '</div>';

    let gridHtml = '<div class="categories-grid grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-4">';
    sortedCats.forEach(([name, val]) => {
        const pct = totalBudget > 0 ? (val / totalBudget * 100).toFixed(1) : 0;
        const color = COLORS[name] || COLORS['Autres'];
        gridHtml += `
            <div class="category-row p-4 bg-white rounded-2xl border border-slate-100 hover:shadow-micro transition-all">
                <div class="category-info flex justify-between mb-2">
                    <span class="category-name text-xs font-semibold text-slate-700">${name}</span>
                    <span class="category-val font-bold text-xs" style="color: ${color}">${formatBudget(val)}</span>
                </div>
                <div class="h-1 bg-slate-50 rounded-full overflow-hidden">
                    <div style="width: ${pct}%; height: 100%; background: ${color}" class="rounded-full"></div>
                </div>
            </div>`;
    });
    gridHtml += '</div>';

    container.innerHTML = `
        <div class="dashboard-container animate-fade-in mb-16">
            <div class="mb-8">
                <span class="dashboard-title flex items-center gap-2 text-[11px] font-black text-slate-400 uppercase tracking-[0.2em] mb-2">
                    <svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2m0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z"></path></svg>
                    ${budgetLabel} au budget primitif ${budgetData.primitifDelib?.title.match(/\b20\d{2}\b/)?.[0] || ''}
                </span>
                <div class="budget-total-val text-4xl md:text-5xl font-black text-slate-900 tracking-tight">${formatBudget(totalBudget)}</div>
                ${budgetData.primitifDelib ? `<p class="text-xs text-slate-500 mt-2">D'après les montants ventilés dans le budget primitif voté le ${formatDate(budgetData.primitifDelib.council_date)}. Les autres décisions financières sont présentées séparément.</p>` : ''}
            </div>
            
            <h4 class="text-[10px] font-black text-slate-400 uppercase tracking-widest mb-4">Répartition thématique de ces montants</h4>
            ${ribbonHtml}
            ${legendHtml}
            ${gridHtml}
        </div>
    `;
    console.log("✅ Dashboard rendu avec succès.");
}

function handleSearch(e) { const t = document.getElementById("nav-search-input"), n = document.getElementById("mobile-search-input"); t && t.value !== e && (t.value = e), n && n.value !== e && (n.value = e), clearTimeout(searchTimeout), searchTimeout = setTimeout(() => { searchQuery = e.toLowerCase().trim(), visibleCouncilsCount = (searchQuery || selectedTopics.length > 0) ? 5 : 2, render() }, 300) }
function loadMore() { visibleCouncilsCount += 2, render(); phCapture('load_more_clicked', {visible_count: visibleCouncilsCount}); }
function updateStats() {
    const complete = completeCouncils();
    const councils = document.getElementById("stat-councils");
    const deliberations = document.getElementById("stat-deliberations");
    if (councils) councils.textContent = complete.length;
    if (deliberations) deliberations.textContent = complete.reduce((n, c) => n + (c.deliberations?.length || 0), 0);
}
function formatDate(e) { if (!e) return "Date inconnue"; try { const t = new Date(e); return isNaN(t.getTime()) ? e : t.toLocaleDateString("fr-FR", { day: "numeric", month: "long", year: "numeric" }) } catch (t) { return e } }

function formatBudget(val) {
    const amount = Number(val);
    if (!Number.isFinite(amount)) return 'Montant non renseigné';
    return amount.toLocaleString('fr-FR', { maximumFractionDigits: 0 }).replace(/\u202f/g, '\u00a0') + ' €';
}

function renderCouncilFinanceCard(deliberations) {
    const financial = deliberations
        .filter(d => d.multiple_amounts || (Number.isFinite(Number(d.budget_impact)) && Number(d.budget_impact) > 0))
        .sort((a, b) => Number(b.budget_impact) - Number(a.budget_impact));

    if (!financial.length) {
        return '';
    }

    const topFinancial = financial.slice(0, 3);
    const typeBadges = {
        'RECETTE': { label: 'Recette', classes: 'bg-emerald-50 text-emerald-700 border-emerald-200' },
        'DÉPENSE': { label: 'Dépense', classes: 'bg-amber-50 text-amber-700 border-amber-200' },
        'CAUTION': { label: 'Caution', classes: 'bg-slate-100 text-slate-700 border-slate-200' }
    };

    const items = topFinancial.map(d => {
        const typeInfo = typeBadges[d.budget_type] || { label: 'Montant', classes: 'bg-slate-100 text-slate-700 border-slate-200' };
        const shortTitle = (d.title || '').length > 90 ? (d.title || '').substring(0, 90) + '…' : (d.title || '');
        return `
            <div class="flex items-center justify-between gap-3 p-3 bg-white border border-slate-100 rounded-xl hover:border-slate-200 transition-colors">
                <div class="min-w-0 flex items-center gap-2">
                    <span class="shrink-0 text-[10px] font-bold uppercase tracking-wider px-2 py-0.5 rounded border ${typeInfo.classes}">${typeInfo.label}</span>
                    <button type="button" onclick="scrollToAndOpenDelib('${d.id}')" class="text-xs sm:text-sm font-medium text-slate-800 hover:text-brand-600 transition-colors truncate text-left cursor-pointer" title="${escapeHTML(d.title)}">
                        ${escapeHTML(shortTitle)}
                    </button>
                </div>
                <span class="text-sm sm:text-base font-black text-slate-900 whitespace-nowrap shrink-0">${d.multiple_amounts ? 'Montants distincts' : formatBudget(d.budget_impact)}</span>
            </div>
        `;
    }).join('');

    return `
        <div class="analysis-card bg-slate-50/50 border border-slate-100 rounded-2xl p-6">
            <span class="block text-xs font-bold text-slate-400 uppercase tracking-widest mb-4">💰 Repères financiers de la séance</span>
            <div class="space-y-2.5">
                ${items}
            </div>
        </div>
    `;
}

// ── Topic Filter Dropdown ──

function getAvailableTopics() {
    const topics = new Set();
    allCouncils.forEach(c => {
        (c.deliberations || []).forEach(d => {
            if (d.topic_tag) topics.add(d.topic_tag);
        });
    });
    return [...topics].sort((a, b) => a.localeCompare(b, 'fr'));
}

function getTopicCounts() {
    const counts = {};
    completeCouncils().forEach(c => {
        (c.deliberations || []).forEach(d => {
            if (d.topic_tag) {
                counts[d.topic_tag] = (counts[d.topic_tag] || 0) + 1;
            }
        });
    });
    return counts;
}

function toggleTopicDropdown(event) {
    if (event) event.stopPropagation();
    const menu = document.getElementById('topic-dropdown-menu');
    if (menu) {
        const expanded = !menu.classList.contains('hidden');
        menu.classList.toggle('hidden');
        document.getElementById('topic-dropdown-btn')?.setAttribute('aria-expanded', !expanded);
    }
}

// Close dropdown when clicking outside
document.addEventListener('click', function(e) {
    const menu = document.getElementById('topic-dropdown-menu');
    const container = document.getElementById('topic-dropdown-container');
    if (menu && container && !container.contains(e.target)) {
        menu.classList.add('hidden');
        document.getElementById('topic-dropdown-btn')?.setAttribute('aria-expanded', 'false');
    }
});

function handleTopicToggle(topic) {
    const idx = selectedTopics.indexOf(topic);
    if (idx > -1) {
        selectedTopics.splice(idx, 1);
    } else {
        selectedTopics.push(topic);
        phCapture('topic_filter_clicked', {topic: topic});
    }
    visibleCouncilsCount = (searchQuery || selectedTopics.length > 0) ? 5 : 2;
    renderTopicDropdown();
    render();
}

function clearAllTopics(event) {
    if (event) {
        event.preventDefault();
        event.stopPropagation();
    }
    selectedTopics = [];
    visibleCouncilsCount = searchQuery ? 5 : 2;
    renderTopicDropdown();
    render();
}

function removeTopicTag(topic, event) {
    if (event) {
        event.preventDefault();
        event.stopPropagation();
    }
    const idx = selectedTopics.indexOf(topic);
    if (idx > -1) {
        selectedTopics.splice(idx, 1);
    }
    visibleCouncilsCount = (searchQuery || selectedTopics.length > 0) ? 5 : 2;
    renderTopicDropdown();
    render();
}

function renderTopicDropdown() {
    const listContainer = document.getElementById('topic-options-list');
    const btnText = document.getElementById('topic-dropdown-btn-text');
    const tagsContainer = document.getElementById('selected-topics-tags');
    if (!listContainer || !btnText) return;

    const topics = getAvailableTopics();
    const counts = allCouncils.some(c => c.partial) ? null : getTopicCounts();

    // 1. Render dropdown checkbox options
    let listHtml = '';
    topics.forEach(topic => {
        const isChecked = selectedTopics.includes(topic);
        const color = COLORS[topic] || COLORS['Autres'];
        const count = counts ? `(${counts[topic] || 0})` : "";
        
        listHtml += `
            <label class="flex items-center gap-3 px-3 py-2 rounded-lg hover:bg-slate-50 cursor-pointer text-sm text-slate-700 transition-colors">
                <input type="checkbox" 
                       class="rounded border-slate-300 text-brand-600 focus:ring-brand-500/20" 
                       ${isChecked ? 'checked' : ''} 
                       onchange="handleTopicToggle('${topic.replace(/'/g, "\\'")}')">
                <span class="w-2.5 h-2.5 rounded-full shrink-0" style="background-color: ${color}"></span>
                <span class="flex-1 truncate">${topic}</span>
                <span class="text-xs text-slate-400 font-medium">${count}</span>
            </label>
        `;
    });
    listContainer.innerHTML = listHtml;

    // 2. Render button text
    if (selectedTopics.length === 0) {
        btnText.textContent = "Toutes les thématiques";
    } else if (selectedTopics.length === 1) {
        btnText.textContent = selectedTopics[0];
    } else {
        btnText.textContent = `${selectedTopics.length} thématiques`;
    }

    // 3. Render dismissible tags
    if (tagsContainer) {
        let tagsHtml = '';
        selectedTopics.forEach(topic => {
            const color = COLORS[topic] || COLORS['Autres'];
            tagsHtml += `
                <span class="inline-flex items-center gap-1.5 px-3 py-1 bg-slate-100 hover:bg-slate-200 text-slate-700 rounded-full text-xs font-semibold transition-colors">
                    <span class="w-1.5 h-1.5 rounded-full shrink-0" style="background-color: ${color}"></span>
                    ${topic}
                    <button onclick="removeTopicTag('${topic.replace(/'/g, "\\'")}', event)" class="hover:text-red-600 font-bold ml-0.5 focus:outline-none shrink-0" aria-label="Supprimer le filtre ${topic}">
                        <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                            <path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M6 18L18 6M6 6l12 12"></path>
                        </svg>
                    </button>
                </span>
            `;
        });
        
        if (selectedTopics.length > 0) {
            tagsHtml += `
                <button onclick="clearAllTopics(event)" class="text-xs font-bold text-slate-400 hover:text-slate-600 transition-colors ml-1 py-1">
                    Effacer tout
                </button>
            `;
        }
        tagsContainer.innerHTML = tagsHtml;
    }
}

function render() {
    const container = document.getElementById("timeline");
    if (!container) return;

    const filteredCouncils = allCouncils.map(council => {
        const matchingDelibs = (council.deliberations || []).filter(d => {
            const matchesSearch = searchQuery === "" || 
                d.title.toLowerCase().includes(searchQuery) || 
                d.summary.toLowerCase().includes(searchQuery) || 
                (d.topic_tag && d.topic_tag.toLowerCase().includes(searchQuery));
            const matchesTopic = selectedTopics.length === 0 || selectedTopics.includes(d.topic_tag);
            return matchesSearch && matchesTopic;
        });
        return matchingDelibs.length > 0 ? { ...council, deliberations: matchingDelibs } : null;
    }).filter(c => c !== null);

    // Event: council_empty for councils with 0 deliberations
    allCouncils.forEach(c => {
      if (!c.deliberations || c.deliberations.length === 0) {
        phCapture('council_empty', {council_id: c.id});
      }
    });

    // Event: search_performed
    if (searchQuery) {
      const resultCount = filteredCouncils.reduce((a, c) => a + c.deliberations.length, 0);
      phCapture('search_performed', {result_count: resultCount, query_length: searchQuery.length});
    }

    // Event: search_no_results
    if (filteredCouncils.length === 0) {
      phCapture('search_no_results', {query_length: searchQuery.length, active_topic: selectedTopics.join(', ') || 'none'});
    }

    const announcer = document.getElementById('search-announcer');
    if (announcer) {
        announcer.textContent = filteredCouncils.length + ' résultat' + (filteredCouncils.length !== 1 ? 's' : '') + ' trouvé' + (filteredCouncils.length !== 1 ? 's' : '');
    }

    const visibleCouncils = filteredCouncils.slice(0, visibleCouncilsCount);
    container.innerHTML = "";

    visibleCouncils.forEach((council, index) => {
        const section = document.createElement("section");
        section.className = "council-group animate-slide-up mb-20";
        section.id = `council-group-${index}`;
        const dateStr = formatDate(council.date), title = escapeHTML(council.title);
        const coverage = coverageText(council);
        const notice = coverage ? `<p class="font-semibold text-slate-700">${coverage}</p>
            ${council.partial ? '<p>Cette séance est exclue des statistiques et synthèses globales.</p>' : ''}` : "";

        const agendaHtml = council.agenda ? `<div class="badge-agenda"><svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M8 7V3m8 4V3m-9 8h10M5 21h14a2 2 0 002-2V7a2 2 0 00-2-2H5a2 2 0 00-2 2v12a2 2 0 002 2z"></path></svg>${council.agenda}</div>` : "";
        
        // A council can contain receipts, expenses, guarantees and budget transfers.
        // Their amounts cannot be combined into a meaningful council total.
        const allDelibs = allCouncils.find(c => c.id === council.id)?.deliberations || council.deliberations || [];
        // Calculate vote climate from every deliberation in the council.
        const votedDelibs = allDelibs.filter(d => hasVote(d.vote));
        const unanimousDelibs = votedDelibs.filter(d => unanimousVote(d.vote));
        const abstentionDelibs = votedDelibs.filter(d => d.vote.abstention > 0);
        const oppositionDelibs = votedDelibs.filter(d => d.vote.contre > 0);
        const isConsensus = votedDelibs.length > 0 && votedDelibs.length === unanimousDelibs.length;
        const hasNonUnanimousVote = oppositionDelibs.length > 0 || abstentionDelibs.length > 0;
        const hasVotesFromDelibs = votedDelibs.length > 0;

        let analysisHtml = "";
        if (!council.partial && (council.analysis || allDelibs.length)) {
            if (allDelibs.length || hasVotesFromDelibs) {
                analysisHtml = `<div class="analysis-grid grid grid-cols-1 gap-4 mt-6">`;
                analysisHtml += renderCouncilFinanceCard(allDelibs);
                if (hasVotesFromDelibs) {
                    const badgeClasses = isConsensus
                        ? "bg-emerald-50 text-emerald-700 border-emerald-200"
                        : hasNonUnanimousVote ? "bg-rose-50 text-rose-700 border-rose-200" : "bg-slate-50 text-slate-700 border-slate-200";
                    const iconSvg = !isConsensus && !hasNonUnanimousVote ? "" : isConsensus
                        ? `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"></path></svg>`
                        : `<svg class="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2.5" d="M13 10V3L4 14h7v7l9-11h-7z"></path></svg>`;
                    const labelText = isConsensus ? "CONSENSUS" : hasNonUnanimousVote ? "VOTES NON UNANIMES" : "DÉCOMPTES INCOMPLETS";

                    // Summary stats line
                    let summaryParts = [`<span class="font-bold text-slate-700">${votedDelibs.length}</span> texte${votedDelibs.length > 1 ? "s" : ""} soumis au vote`];
                    if (unanimousDelibs.length > 0) summaryParts.push(`<span class="font-semibold text-emerald-600">${unanimousDelibs.length} unanime${unanimousDelibs.length > 1 ? "s" : ""}</span>`);
                    if (abstentionDelibs.length > 0) summaryParts.push(`<span class="font-semibold text-amber-500">${abstentionDelibs.length} avec abstention${abstentionDelibs.length > 1 ? "s" : ""}</span>`);
                    if (oppositionDelibs.length > 0) summaryParts.push(`<span class="font-semibold text-rose-600">${oppositionDelibs.length} avec voix contre</span>`);
                    const summaryLine = summaryParts.join(' · ');

                    // Opposition detail rows
                    let oppositionRows = "";
                    if (oppositionDelibs.length > 0) {
                        const rows = oppositionDelibs.map(d => {
                            const totalD = voteTotal(d.vote);
                            const absText = d.vote.abstention > 0 ? ` · <span class="text-amber-500">${d.vote.abstention} abstention${d.vote.abstention > 1 ? "s" : ""}</span>` : "";
                            const shortTitle = (d.title || "").length > 100 ? (d.title || "").substring(0, 100) + "…" : (d.title || "");
                            return `<div class="flex flex-col gap-0.5 py-2 border-t border-slate-100/80 first:border-t-0"><div class="flex items-center gap-2 flex-wrap"><span class="text-[10px] font-bold uppercase tracking-wider text-slate-400">${d.topic_tag || "Délibération"}</span><span class="text-[11px] font-bold text-rose-600">${d.vote.contre} contre</span><span class="text-[11px] text-slate-400">${totalD ? 'sur ' + totalD : ''}</span>${absText}</div><p class="text-[11px] text-slate-500 leading-snug">${shortTitle} <button onclick="scrollToAndOpenDelib('${d.id}')" class="text-brand-600 hover:text-brand-700 hover:underline font-semibold ml-1 cursor-pointer">voir la délibération →</button></p></div>`;
                        }).join("");
                        oppositionRows = `<div class="mt-3 pt-1">${rows}</div>`;
                    }

                    analysisHtml += `<div class="analysis-card bg-slate-50/50 border border-slate-100 rounded-2xl p-6"><span class="block text-[10px] font-black text-slate-400 uppercase tracking-widest mb-4">⚖️ Climat des Votes</span><div class="flex items-center gap-3 mb-4"><div class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border font-bold text-xs tracking-wide uppercase shadow-sm ${badgeClasses}">${iconSvg} ${labelText}</div><span class="text-[11px] font-medium text-slate-400">Tendance du conseil</span></div><p class="text-[11px] text-slate-500 leading-relaxed">${summaryLine}</p>${oppositionRows}</div>`;
                }
                analysisHtml += `</div>`;
            }
        }
        

        section.innerHTML = `
            <div class="flex items-center gap-6 mb-8">
                <div class="h-px flex-1 bg-slate-200/60"></div>
                <h2 class="text-[13px] font-semibold text-slate-500 uppercase tracking-[0.15em] bg-white px-6 py-2.5 rounded-full shadow-micro">${dateStr}</h2>
                <div class="h-px flex-1 bg-slate-200/60"></div>
            </div>
            <div class="bg-white rounded-[2rem] shadow-card overflow-hidden mt-5 md:mt-0">
                <div class="px-4 pt-5 pb-[10px] md:px-12 md:py-10 border-b border-slate-100/60">
                    ${agendaHtml}
                    <h3 class="text-2xl md:text-3xl font-bold text-slate-900 pt-4 md:pt-0 mb-4 tracking-tight">${title}</h3>
                    ${notice}
                    ${analysisHtml}
                </div>
                <div class="divide-y divide-slate-100/50">${council.deliberations.map(d => renderDeliberationRow(d)).join("")}</div>
            </div>`;
        container.appendChild(section);
    });

    if (filteredCouncils.length > visibleCouncilsCount) {
        const remaining = filteredCouncils.length - visibleCouncilsCount;
        const loadMoreBtn = document.createElement("button");
        loadMoreBtn.id = "btn-load-more";
        loadMoreBtn.onclick = () => {
            const oldCount = visibleCouncilsCount;
            loadMore();
            const firstNewCouncil = document.getElementById(`council-group-${oldCount}`);
            if (firstNewCouncil) {
                firstNewCouncil.setAttribute("tabindex", "-1");
                firstNewCouncil.focus({ preventScroll: true });
            }
        };
        loadMoreBtn.className = "w-full py-5 bg-white rounded-2xl text-slate-600 hover:text-brand-600 font-medium text-sm tracking-wide transition-all shadow-micro group active:scale-[0.98] min-h-[44px] mb-12";
        loadMoreBtn.innerHTML = `<div class="flex items-center justify-center gap-2"><span>Voir plus</span><span class="text-xs text-slate-500 font-normal">(${remaining} restants)</span><svg class="w-4 h-4 opacity-40 group-hover:translate-y-0.5 transition-transform" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"></path></svg></div>`;
        container.appendChild(loadMoreBtn);
    }
}

function hasVote(vote) {
    return vote && (vote.has_vote || vote.pour != null || vote.contre != null || vote.abstention != null);
}

function voteTotal(vote) {
    if (!vote || ![vote.pour, vote.contre, vote.abstention].every(n => Number.isInteger(n) && n >= 0)) return null;
    return vote.pour + vote.contre + vote.abstention;
}

function unanimousVote(vote) {
    return voteTotal(vote) > 0 && vote.contre === 0 && vote.abstention === 0;
}

function renderDeliberationRow(e) {
    const t = `delib-${Math.random().toString(36).substr(2, 9)}`, 
          n = hasVote(e.vote),
          s = voteTotal(e.vote),
          a = s > 0 ? e.vote.pour / s * 100 : 0,
          r = unanimousVote(e.vote),
          o = highlightText(smartCapitalize(e.title), searchQuery, e.acronyms), 
          l = highlightText(e.summary, searchQuery, e.acronyms), 
          i = highlightText(e.topic_tag || "Délibération", searchQuery);
    
    const budgetChanges = Array.isArray(e.budget_changes) ? e.budget_changes : [];
    const budgetChangeRows = budgetChanges.map(change => {
        const direction = change.direction === 'BAISSE' ? 'baisse' : 'hausse';
        const period = change.period ? escapeHTML(change.period) : 'la période concernée';
        const scope = change.scope === 'AP' ? 'Enveloppe autorisée pour engager le projet sur plusieurs années (AP)' :
            change.scope === 'CP' ? `Paiements prévus en ${period} (CP)` : 'Montant budgétaire';
        const label = change.label ? ` — ${escapeHTML(change.label)}` : '';
        return `<p class="text-xs text-slate-700">${scope}${label} : ${direction} de <strong>${formatBudget(change.amount)}</strong></p>`;
    }).join('');

    // Badge budgétaire pour Option C
    let budgetBadge = '';
    if (budgetChanges.length > 0) {
        budgetBadge = `<span class="inline-flex items-center whitespace-nowrap shrink-0 px-2 py-0.5 rounded text-[10px] font-bold bg-blue-50 text-blue-700 border border-blue-200 ml-2 shadow-sm">↕ Budget ajusté</span>`;
    } else if (e.multiple_amounts) {
        budgetBadge = '<span class="text-xs font-semibold ml-2">Plusieurs montants distincts</span>';
    } else if (e.budget_impact > 0) {
        let badgeClasses = 'bg-slate-100 text-slate-700 border-slate-200';
        let icon = '💰';
        let typeLabel = 'Montant mentionné';
        if (e.budget_type === 'DÉPENSE') { badgeClasses = 'bg-slate-50 text-slate-600 border-slate-200'; icon = '💰'; typeLabel = 'Dépense'; }
        else if (e.budget_type === 'RECETTE') { badgeClasses = 'bg-emerald-50 text-emerald-700 border-emerald-200'; icon = '🟢'; typeLabel = 'Recette'; }
        else if (e.budget_type === 'CAUTION') { badgeClasses = 'bg-amber-50 text-amber-700 border-amber-200'; icon = '🟠'; typeLabel = 'Caution'; }
        budgetBadge = `<span class="inline-flex items-center whitespace-nowrap shrink-0 px-2 py-0.5 rounded text-[10px] font-bold ${badgeClasses} border ml-2 shadow-sm">${icon} ${typeLabel} : ${formatBudget(e.budget_impact)}</span>`;
    }
    let c = "";
    if (e.analysis_data) {
        // Détail budgétaire dans Éclairage pour Option C
        let budgetDetail = '';
        if (budgetChanges.length > 0) {
            budgetDetail = `
                <div class="mb-6">
                    <p class="text-[11px] font-semibold text-brand-600 uppercase tracking-widest mb-1.5">Variations budgétaires</p>
                    <div class="space-y-1">${budgetChangeRows}</div>
                    <p class="text-[11px] text-slate-500 mt-2">L’enveloppe autorisée couvre l’engagement d’un projet sur plusieurs années. Les paiements prévus indiquent les sommes prévues pour l’année concernée.</p>
                    ${e.budget_note ? `<p class="text-xs text-slate-600 mt-2">${escapeHTML(e.budget_note)}</p>` : ''}
                </div>
            `;
        } else if (e.budget_impact > 0) {
            let badgeClasses = 'text-slate-600 bg-slate-100 border-slate-200'; // Fallback
            let icon = '💰';
            let typeLabel = e.budget_type || 'montant mentionné';
        
            switch (e.budget_type) {
                case 'DÉPENSE':
                    badgeClasses = 'text-slate-600 bg-slate-50 border-slate-200';
                    icon = '💰';
                    break;
                case 'RECETTE':
                    badgeClasses = 'text-emerald-700 bg-emerald-50 border-emerald-200';
                    icon = '🟢';
                    break;
                case 'CAUTION':
                    badgeClasses = 'text-amber-700 bg-amber-50 border-amber-200';
                    icon = '🟠';
                    break;
            }
        
            const typeHtml = typeLabel ? `<span class="opacity-75 ml-1 hidden sm:inline">(${typeLabel.toLowerCase()})</span>` : '';
            
            budgetDetail = `
                <div class="mb-6">
                    <p class="text-[11px] font-semibold text-brand-600 uppercase tracking-widest mb-1.5">Impact Financier</p>
                    <div class="inline-flex items-center whitespace-nowrap shrink-0 gap-1.5 px-2.5 py-1 rounded border ${badgeClasses} text-[13px] font-bold shadow-sm">
                        <span>${icon}</span>
                        <span>${formatBudget(e.budget_impact)}</span>
                        ${typeHtml}
                    </div>
                    ${e.budget_note ? `<p class="text-xs text-slate-600 mt-2">${escapeHTML(e.budget_note)}</p>` : ''}
                </div>
            `;
        }

        let impactsHtml = '';
        // On masque silencieusement si l'IA a retourné "Néant"
        if (e.analysis_data.impacts && e.analysis_data.impacts.toLowerCase() !== 'néant' && e.analysis_data.impacts !== 'null') {
            impactsHtml = `<div class="mb-6 last:mb-0"><p class="text-[11px] font-semibold text-brand-600 uppercase tracking-widest mb-1.5">Impacts concrets</p><p class="text-[15px] text-slate-500 leading-relaxed">${highlightText(e.analysis_data.impacts, searchQuery, e.acronyms)}</p></div>`;
        }

        const otherSections = [
            { label: "Contexte", content: e.analysis_data.contexte }, 
            { label: "Décision prise", content: e.analysis_data.decision }, 
            { label: "Points débattus", content: e.analysis_data.points_debattus }
        ].filter(s => s.content && "null" !== s.content).map(t => `<div class="mb-6 last:mb-0"><p class="text-[11px] font-semibold text-brand-600 uppercase tracking-widest mb-1.5">${escapeHTML(t.label)}</p><p class="text-[15px] text-slate-500 leading-relaxed">${highlightText(t.content, searchQuery, e.acronyms)}</p></div>`).join("");

        const sections = otherSections + impactsHtml;
        
        if (budgetDetail || sections) {
            c = `<div class="bg-brand-50/50 rounded-xl px-3 py-5 md:px-4 border border-brand-100/60 mb-8"><h5 class="text-[11px] font-semibold text-brand-700 uppercase tracking-widest mb-5 flex items-center gap-2"><svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9.663 17h4.673M12 3v1m6.364 1.636l-.707.707M21 12h-1M4 12H3m3.343-5.657l-.707-.707m2.828 9.9a5 5 0 117.072 0l-.548.547A3.374 3.374 0 0014 18.469V19a2 2 0 11-4 0v-.531c0-.895-.356-1.754-.988-2.386l-.548-.547z"></path></svg>Éclairage</h5>${budgetDetail}${sections}</div>`;
        }
    }
    const d = n ? `<div class="bg-white rounded-2xl p-6 shadow-micro border border-slate-100/80">\n            <div class="flex items-center justify-between mb-5">\n                <h5 class="text-[11px] font-semibold text-slate-900 uppercase tracking-widest">Vote</h5>\n                ${r ? '<span class="inline-flex items-center gap-1 text-[11px] font-semibold text-emerald-700 bg-emerald-50 border border-emerald-100 px-2 py-0.5 rounded-full ml-2">Unanimité</span>' : ""}\n            </div>\n            ${r ? `<div class="flex items-center gap-3"><div class="h-1.5 flex-1 bg-emerald-500 rounded-full"></div><span class="text-sm font-semibold text-emerald-700">${e.vote.pour} pour</span></div>` : `<div class="space-y-3">${renderVoteBar("Pour", e.vote.pour, s, "bg-emerald-500")}${renderVoteBar("Contre", e.vote.contre, s, "bg-rose-400")}${renderVoteBar("Abstention", e.vote.abstention, s, "bg-slate-300")}</div>`}\n           </div>` : '<div class="bg-slate-50 rounded-2xl p-6 border border-slate-100/50">\n            <p class="text-[11px] font-medium text-slate-600 uppercase tracking-widest text-center">Pas de vote enregistré</p>\n           </div>';
    
    return `<div class="group/item border-b border-slate-100 last:border-0" data-delib-id="${e.id}">
        <div class="relative flex items-center">
            <button onclick="toggleDelib('${t}')" id="btn-${t}" aria-expanded="false" aria-controls="content-${t}" class="delib-trigger flex-1 text-left pl-4 pr-12 py-4 md:pl-12 md:pr-24 md:py-6 flex items-center gap-4 min-h-[64px]">
                <!-- Chevron on the left -->
                <div class="w-8 h-8 rounded-full bg-slate-50 flex items-center justify-center text-slate-300 group-hover/item:text-brand-600 group-hover/item:bg-brand-50 transition-all shrink-0">
                    <svg id="icon-${t}" class="w-4 h-4 transition-transform duration-300" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M19 9l-7 7-7-7"></path></svg>
                </div>
                
                <div class="flex-1 min-w-0">
                    <div class="flex flex-wrap items-center gap-2 mb-2">
                        <span class="w-1.5 h-1.5 rounded-full ${a > 50 || r ? "bg-emerald-400" : s > 0 ? "bg-amber-400" : "bg-slate-300"} shrink-0"></span>
                        <span class="text-[11px] font-medium text-slate-600 uppercase tracking-widest">${i}</span>
                        ${budgetBadge}
                        ${r ? '<span class="text-[10px] font-semibold text-emerald-700 bg-emerald-50 px-1.5 py-0.5 rounded">Unanime</span>' : ""}
                    </div>
                    <h4 class="text-base font-semibold text-slate-800 group-hover/item:text-brand-600 transition-colors leading-snug">${o}</h4>
                </div>
            </button>
            
            <!-- Share button on the right, vertically centered in the header -->
            <button class="absolute right-4 md:right-12 top-1/2 -translate-y-1/2 w-8 h-8 rounded-full bg-slate-50 hover:bg-brand-50 flex items-center justify-center text-slate-400 hover:text-brand-600 transition-all shrink-0 md:opacity-0 group-hover/item:opacity-100 z-10" title="Copier le lien de partage" aria-label="Partager cette délibération" onclick="copyShareLink('${e.id}')">
                <svg class="w-4 h-4" fill="none" stroke="currentColor" stroke-width="2" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" d="M15 15l6-6m0 0l-6-6m6 6H9a6 6 0 00-6 6v3"></path></svg>
            </button>
        </div>
        <div id="content-${t}" class="delib-panel" role="region" aria-labelledby="btn-${t}">
            <div class="delib-panel-inner">
                <div class="border-t border-slate-100/60 bg-slate-50/30">
                    <div class="px-4 pt-5 pb-5 md:px-12 md:py-8">
                        <div class="grid grid-cols-1 lg:grid-cols-12 gap-8">
                            <div class="lg:col-span-7">
                                <p class="text-slate-500 leading-relaxed text-base mb-8">${l}</p>
                                ${c}
                                ${renderEssentialFacts(e)}
                                <div class="mt-8 pt-8 border-t border-slate-100/60 flex flex-wrap gap-4">
                                    <a href="${e.pdf_url}" target="_blank" class="inline-flex items-center gap-2 text-xs font-bold text-brand-600 hover:text-brand-700 bg-brand-50 px-4 py-2 rounded-lg transition-all border border-brand-100 hover:shadow-sm">
                                        <svg class="w-3.5 h-3.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 10v6m0 0l-3-3m3 3l3-3m2 8H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"></path></svg>
                                        Consulter le PDF officiel
                                    </a>
                                </div>
                            </div>
                            <div class="lg:col-span-5">
                                ${d}
                            </div>
                        </div>
                    </div>
                </div>
            </div>
        </div>
    </div>`;
}

function renderEssentialFacts(deliberation) {
    const facts = deliberation.essential_facts;
    if (!Array.isArray(facts) || facts.length === 0) return "";
    const pdf = deliberation.pdf_url || "";
    const safePDF = /^https?:\/\//i.test(pdf) ? escapeHTML(pdf.split("#")[0]).replaceAll('"', "&quot;") : "";
    const items = facts.filter(f => f && f.text && Number.isInteger(f.page) && f.page > 0).map(f => {
        const page = safePDF
            ? `<a class="underline text-brand-600" href="${safePDF}#page=${f.page}" target="_blank" rel="noopener">p. ${f.page}</a>`
            : `p. ${f.page}`;
        return `<li>${escapeHTML(f.text)} <span class="text-xs">(${page})</span></li>`;
    });
    if (!items.length) return "";
    return `<details${deliberation.multiple_amounts ? ' open' : ''} class="mb-6 text-sm text-slate-700"><summary class="cursor-pointer font-semibold">Faits essentiels et sources</summary><ul class="mt-3 space-y-2">${items.join("")}</ul></details>`;
}

function renderVoteBar(label, count, total, color) {
    const bar = total > 0
        ? `<div class="h-1.5 bg-slate-100 rounded-full overflow-hidden"><div class="${color} h-full rounded-full transition-all duration-500" style="width:${count / total * 100}%"></div></div>`
        : "";
    return `<div><div class="flex justify-between text-[11px] font-medium mb-1"><span class="text-slate-600">${label}</span><span class="text-slate-600 font-semibold">${count ?? "Non renseigné"}</span></div>${bar}</div>`;
}
function toggleDelib(e) { const t = document.getElementById(`content-${e}`), n = document.getElementById(`icon-${e}`), s = document.getElementById(`btn-${e}`); if (!t || !n || !s) return; const a = t.classList.contains("is-open"); t.classList.toggle("is-open"), n.classList.toggle("rotate-180"), s.setAttribute("aria-expanded", a ? "false" : "true"); if (!a) { const r = s.closest('[data-delib-id]'); if (r) { const d = r.getAttribute('data-delib-id'); let g = 'unknown'; s.querySelectorAll('span').forEach(x => { if (x.className.includes('tracking-widest') && x.className.includes('uppercase')) g = x.textContent.trim() }); phCapture('deliberation_expanded', {deliberation_id: d, topic_tag: g}) } } }
function scrollToAndOpenDelib(delibId) {
    history.replaceState(null, '', '#delib-' + delibId);
    const container = document.querySelector(`[data-delib-id="${delibId}"]`);
    if (!container) return;
    container.scrollIntoView({ behavior: 'smooth', block: 'center' });
    const button = container.querySelector('.delib-trigger');
    const panel = container.querySelector('.delib-panel');
    if (button && panel && !panel.classList.contains('is-open')) {
        button.click();
    }
}

function copyShareLink(delibId) {
    const url = window.location.origin + window.location.pathname + '#delib-' + delibId;
    if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(url)
            .then(() => showToast("Lien copié !"))
            .catch(() => prompt("Copier le lien de partage :", url));
    } else {
        prompt("Copier le lien de partage :", url);
    }
}

function showToast(message) {
    const toast = document.createElement('div');
    toast.className = 'fixed bottom-6 left-1/2 -translate-x-1/2 bg-slate-900 text-white px-5 py-3 rounded-2xl shadow-xl z-[200] transition-opacity duration-300';
    toast.textContent = message;
    document.body.appendChild(toast);
    setTimeout(() => {
        toast.style.opacity = '0';
        setTimeout(() => toast.remove(), 300);
    }, 2000);
}

function toggleView(viewName) {
    phCapture('view_toggled', {view: viewName});
    const timelineView = document.getElementById("timeline");
    const budgetView = document.getElementById("budget-view");
    const chipsBar = document.getElementById("topic-chips-bar");
    const navBudgetBtn = document.getElementById("nav-budget-btn");
    const navTimelineBtn = document.getElementById("nav-timeline-btn");

    if (viewName === 'budget') {
        if(timelineView) timelineView.classList.add("hidden");
        if(budgetView) budgetView.classList.remove("hidden");
        if(chipsBar) chipsBar.classList.add("hidden");

        if(navBudgetBtn) {
            navBudgetBtn.classList.add("text-brand-700", "font-bold");
            navBudgetBtn.classList.remove("text-slate-500", "font-medium");
            navBudgetBtn.setAttribute('aria-current', 'page');
        }
        if(navTimelineBtn) {
            navTimelineBtn.classList.remove("text-brand-700", "font-bold");
            navTimelineBtn.classList.add("text-slate-500", "font-medium");
            navTimelineBtn.removeAttribute('aria-current');
        }

        renderBudgetView();
    } else {
        if(timelineView) timelineView.classList.remove("hidden");
        if(budgetView) budgetView.classList.add("hidden");
        if(chipsBar) chipsBar.classList.remove("hidden");

        if(navTimelineBtn) {
            navTimelineBtn.classList.add("text-brand-700", "font-bold");
            navTimelineBtn.classList.remove("text-slate-500", "font-medium");
            navTimelineBtn.setAttribute('aria-current', 'page');
        }
        if(navBudgetBtn) {
            navBudgetBtn.classList.remove("text-brand-700", "font-bold");
            navBudgetBtn.classList.add("text-slate-500", "font-medium");
            navBudgetBtn.removeAttribute('aria-current');
        }
    }
}

function renderBudgetView() {
    renderDashboard();
    const container = document.getElementById("budget-detail");
    if (!container) return;

    const budgetData = getBudgetData();

    // 1. Générer le HTML du Budget Primitif thématique
    const thematicData = {};
    if (budgetData.primitifDelib) {
        const d = budgetData.primitifDelib;
        (d.budget_breakdown || []).forEach(item => {
            if (!item.amount || item.amount <= 0) return;
            const theme = item.topic_tag || 'Administration';
            if (!thematicData[theme]) thematicData[theme] = { total: 0, delibs: [], breakdowns: [] };
            thematicData[theme].total += item.amount;
            thematicData[theme].breakdowns.push({
                label: item.label || item.topic_tag,
                amount: item.amount,
                council_date: budgetData.primitifDelib.council_date,
                source_title: d.title,
                source_pdf: d.pdf_url,
            });
        });
    }

    const sortedThemes = Object.entries(thematicData).sort((a, b) => b[1].total - a[1].total);
    let primHtml = '';

    sortedThemes.forEach(([themeName, themeData]) => {
        const themeColor = COLORS[themeName] || COLORS['Autres'];
        const percentage = budgetData.totalBudget > 0 ? ((themeData.total / budgetData.totalBudget) * 100).toFixed(1) : 0;
        
        primHtml += `
            <div class="mb-8">
                <div class="flex items-center justify-between border-b border-slate-200 pb-2 mb-4">
                    <div class="flex items-center gap-2.5">
                        <div class="w-3.5 h-3.5 rounded" style="background-color: ${themeColor}"></div>
                        <h4 class="text-xl font-bold text-slate-800">${themeName}</h4>
                        <span class="text-xs font-semibold text-slate-500 bg-slate-100 px-1.5 py-0.5 rounded">${percentage}%</span>
                    </div>
                    <div class="text-lg font-bold" style="color: ${themeColor}">${formatBudget(themeData.total)}</div>
                </div>
                <div class="bg-white rounded-2xl shadow-card overflow-hidden">
                    <div class="divide-y divide-slate-100/50">
        `;

        if (themeData.breakdowns && themeData.breakdowns.length > 0) {
            const breakdownsBySource = {};
            themeData.breakdowns.forEach(b => {
                const key = b.source_title + '|' + b.council_date;
                if (!breakdownsBySource[key]) breakdownsBySource[key] = { title: b.source_title, date: b.council_date, pdf: b.source_pdf, lines: [] };
                breakdownsBySource[key].lines.push(b);
            });
            Object.values(breakdownsBySource).forEach(src => {
                src.lines.sort((a, b) => b.amount - a.amount);
                const srcTotal = src.lines.reduce((s, l) => s + l.amount, 0);
                const linesHtml = src.lines.map(l => `
                    <div class="flex items-center justify-between py-2 border-b border-slate-100/60 last:border-0">
                        <span class="text-[13px] text-slate-600 leading-snug flex-1 pr-4">${escapeHTML(l.label)}</span>
                            <span class="text-[13px] font-semibold text-slate-800 shrink-0">${formatBudget(l.amount)}</span>
                    </div>`).join('');
                primHtml += `
                    <div class="px-4 py-5 md:px-6 md:py-5">
                        <div class="flex items-center gap-2 mb-2">
                            <span class="w-1.5 h-1.5 rounded-full bg-amber-400 shrink-0"></span>
                            <span class="text-[10px] font-semibold text-slate-500 uppercase tracking-widest">${formatDate(src.date)}</span>
                            <span class="inline-flex items-center whitespace-nowrap shrink-0 px-2 py-0.5 rounded text-[9px] font-bold bg-amber-50 text-amber-700 border border-amber-100 ml-2 shadow-sm">💰 ${formatBudget(srcTotal)}</span>
                        </div>
                        <h5 class="text-sm font-semibold text-slate-700 mb-3">${escapeHTML(src.title)}</h5>
                        <div class="bg-slate-50/60 rounded-xl px-4 py-1">${linesHtml}</div>
                        ${src.pdf ? `<div class="mt-3"><a href="${src.pdf}" target="_blank" class="inline-flex items-center gap-1.5 text-[11px] font-bold text-brand-600 hover:text-brand-700 bg-brand-50 px-3 py-1.5 rounded-lg transition-all border border-brand-100 hover:shadow-sm"><svg class="w-3 h-3" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 10v6m0 0l-3-3m3 3l3-3m2 8H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"></path></svg>Consulter le PDF officiel</a></div>` : ''}
                    </div>`;
            });
        }

        primHtml += `
                    </div>
                </div>
            </div>
        `;
    });

    // 2. Générer le HTML des Projets Complémentaires
    let projectsHtml = '';
    if (budgetData.otherFinancialDelibs && budgetData.otherFinancialDelibs.length > 0) {
        budgetData.otherFinancialDelibs.sort((a, b) => b.council_date.localeCompare(a.council_date));
        budgetData.otherFinancialDelibs.forEach(d => {
            projectsHtml += renderDeliberationRow(d);
        });
    } else {
        projectsHtml = `<div class="text-center py-8 text-slate-500 text-sm">Aucun autre projet budgétaire enregistré.</div>`;
    }

    // 3. Générer le HTML des Ajustements
    let adjustmentsHtml = '';
    if (budgetData.adjustments && budgetData.adjustments.length > 0) {
        budgetData.adjustments.sort((a, b) => b.date.localeCompare(a.date));
        budgetData.adjustments.forEach(adj => {
            adjustmentsHtml += `
                <div class="p-4 bg-slate-50/50 rounded-2xl border border-slate-100 hover:shadow-micro transition-all">
                    <div class="flex items-center gap-2 mb-1.5">
                        <span class="text-[9px] font-bold text-slate-400 uppercase tracking-widest">${formatDate(adj.date)}</span>
                        <span class="text-[10px] font-black text-slate-600 bg-slate-100 px-1.5 py-0.5 rounded ml-auto">${formatBudget(adj.amount)}</span>
                    </div>
                    <p class="text-xs font-semibold text-slate-800 leading-snug mb-2">${escapeHTML(adj.title)}</p>
                    ${adj.pdf ? `<a href="${adj.pdf}" target="_blank" class="text-[10px] font-bold text-brand-600 hover:underline inline-flex items-center gap-1"><svg class="w-2.5 h-2.5" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 10v6m0 0l-3-3m3 3l3-3m2 8H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z"></path></svg>PDF officiel</a>` : ''}
                </div>
            `;
        });
    } else {
        adjustmentsHtml = `<div class="text-center py-6 text-slate-400 text-xs">Aucun ajustement enregistré.</div>`;
    }

    // 4. Assembler le tout dans une grille responsive
    container.innerHTML = `
        <div class="grid grid-cols-1 lg:grid-cols-12 gap-8">
            <!-- Colonne gauche/principale : Budget Primitif et Projets Réels -->
            <div class="lg:col-span-8 space-y-12">
                <div>
                    <h3 class="text-2xl font-bold text-slate-900 mb-6 flex items-center gap-2.5">
                        📊 Dépenses détaillées du budget primitif
                    </h3>
                    <div class="space-y-8">
                        ${primHtml}
                    </div>
                </div>
                
                <div>
                    <h3 class="text-2xl font-bold text-slate-900 mb-6 flex items-center gap-2.5">
                        ✨ Autres décisions financières
                    </h3>
                    <p class="text-sm text-slate-500 leading-relaxed mb-6">
                        Ces délibérations mentionnent des dépenses, des recettes ou d'autres montants. Ils ne sont pas additionnés au budget primitif : une même somme peut figurer dans plusieurs décisions.
                    </p>
                    <div class="bg-white rounded-[2rem] shadow-card overflow-hidden">
                        <div class="divide-y divide-slate-100/50">
                            ${projectsHtml}
                        </div>
                    </div>
                </div>
            </div>
            
            <!-- Colonne droite : Historique et Ajustements de Trésorerie -->
            <div class="lg:col-span-4 space-y-6">
                <h3 class="text-xl font-bold text-slate-900 flex items-center gap-2">
                    ⚙️ Autres décisions comptables
                </h3>
                <div class="bg-white rounded-[2.5rem] shadow-card p-6 border border-slate-100/80 space-y-6">
                    <p class="text-xs text-slate-500 leading-relaxed border-l-2 border-brand-200 pl-3">
                        Ces votes concernent notamment des ajustements budgétaires, des comptes financiers et des affectations de résultats.
                    </p>
                    <div class="space-y-4">
                        ${adjustmentsHtml}
                    </div>
                </div>
            </div>
        </div>
    `;
}

init();
document.addEventListener('keydown',function(e){if(e.key!=='Escape')return;const modals=[{el:document.getElementById('about-modal'),toggle:toggleAboutModal},{el:document.getElementById('team-modal'),toggle:toggleTeamModal},{el:document.getElementById('contact-modal'),toggle:toggleContactModal}];for(const m of modals){if(m.el&&!m.el.classList.contains('hidden')){m.toggle(false);break;}}});
const contactForm = document.getElementById("contact-form"), contactStatus = document.getElementById("contact-status");
contactForm && contactForm.addEventListener("submit", async e => { e.preventDefault(); const t = { name: document.getElementById("contact-name").value, email_sender: document.getElementById("contact-email").value, message: document.getElementById("contact-message").value }; try { e.submitter && (e.submitter.disabled = !0); const n = await fetch("https://zq7qfmhra1.execute-api.eu-west-3.amazonaws.com/prod/contact", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(t) }), s = await n.json().catch(() => ({})); n.ok ? (phCapture('contact_form_submitted', {success: true}), contactStatus.textContent = "Message envoyé avec succès.", contactStatus.className = "text-sm font-medium text-center py-2 rounded-xl text-green-600 bg-green-50 block", contactForm.reset()) : (phCapture('contact_form_submitted', {success: false}), contactStatus.textContent = s.error || "Erreur lors de l'envoi.", contactStatus.className = "text-sm font-medium text-center py-2 rounded-xl text-red-600 bg-red-50 block") } catch (e) { contactStatus.textContent = "Erreur réseau. Impossible de contacter le serveur.", contactStatus.className = "text-sm font-medium text-center py-2 rounded-xl text-red-600 bg-red-50 block", "undefined" != typeof turnstile && "undefined" != typeof contactWidgetId && turnstile.reset(contactWidgetId) } finally { e.submitter && (e.submitter.disabled = !1) } });

const newsletterForm = document.getElementById("newsletter-form"), newsletterStatus = document.getElementById("newsletter-status"), newsletterEmail = document.getElementById("newsletter-email"), newsletterCheckbox = document.getElementById("newsletter-checkbox"), newsletterSubmit = document.getElementById("newsletter-submit"), newsletterConfirm = document.getElementById("newsletter-confirm"), newsletterConfirmEmail = document.getElementById("newsletter-confirm-email");
newsletterCheckbox && newsletterCheckbox.addEventListener("change", () => { newsletterSubmit.disabled = !newsletterCheckbox.checked; });
newsletterForm && newsletterForm.addEventListener("submit", async e => { e.preventDefault(); const email = newsletterEmail.value; try { e.submitter && (e.submitter.disabled = !0); const n = await fetch("https://zq7qfmhra1.execute-api.eu-west-3.amazonaws.com/prod/subscribe", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ email }) }), s = await n.json().catch(() => ({})); n.ok ? (phCapture('newsletter_form_submitted', {success: true}), newsletterForm.classList.add("hidden"), newsletterConfirmEmail.textContent = email, newsletterConfirm.classList.remove("hidden")) : (phCapture('newsletter_form_submitted', {success: false}), newsletterStatus.textContent = s.error || "Oups ! Une erreur est survenue lors de l'inscription. Merci de réessayer d'ici quelques instants.", newsletterStatus.className = "text-sm font-medium text-center py-3 px-4 rounded-xl text-rose-400 bg-rose-400/10 border border-rose-400/20 block") } catch (e) { newsletterStatus.textContent = "Nous n'avons pas réussi à vous inscrire. Merci de vérifier votre connexion ou de réessayer plus tard.", newsletterStatus.className = "text-sm font-medium text-center py-3 px-4 rounded-xl text-rose-400 bg-rose-400/10 border border-rose-400/20 block" } finally { e.submitter && (e.submitter.disabled = !1) } });

// ── Scroll Depth Tracking ──
let scrollDepthTimer;
window.addEventListener('scroll', () => {
  clearTimeout(scrollDepthTimer);
  scrollDepthTimer = setTimeout(() => {
    const scrollTop = window.scrollY || document.documentElement.scrollTop;
    const docHeight = document.documentElement.scrollHeight - window.innerHeight;
    if (docHeight <= 0) return;
    const pct = Math.round((scrollTop / docHeight) * 100);
    [25, 50, 75, 100].forEach(depth => {
      if (pct >= depth && !scrollDepthTracked[depth]) {
        scrollDepthTracked[depth] = true;
        phCapture('scroll_depth_reached', {depth: depth});
      }
    });
  }, 200);
}, {passive: true});
