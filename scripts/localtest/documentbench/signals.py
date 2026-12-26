"""Private triage index, independent of candidates. Hits never authorize a fact."""
import re

from evidence import locate
from measure import normalize
from relations import vote

# Infinitives in the operative part identify proposals, even when rejected.
ACTIONS = re.compile(
    r"\b(?P<request>solliciter|demander|déposer une demande)|\b(?P<grant>attribuer|accorder|allouer|octroyer)"
    r"|\b(?P<change>ajuster|modifier|réviser|augmenter|réduire)|\b(?P<approval>approuver)"
    r"|\b(?P<schedule>verser|procéder au versement)\b", re.I)
CONDITION = re.compile(
    r"\b(?:subordonn\w*|sous peine|faute de|à défaut|sous (?:condition|réserve)|si(?! tel est votre avis)|"
    r"tenu[e]? de|à compter|ne pourra|sous \d+|uniquement|après (?:réception|obtention)|"
    r"sur présentation|tant que|dès que|transmett\w*|restitu\w*|caduc\w*|obligatoire|"
    r"doit|devra|exige\w*|préalable|justificatif\w*|condition\w*|au plus tard|rembours\w*)\b", re.I)
PRICE = re.compile(r"(?<![\w.,+−-])([1-9]\d*(?: \d{3})*)(?:,(\d\d))?\s*(?:€|euros?\b)", re.I)
OUTCOME = re.compile(r"\b(?:ADOPTÉE À (?:LA MAJORITÉ|L'UNANIMITÉ)|REJETÉE)\b")


def index(pages):
    """Report zones to revisit. Prices are unsigned mentions, never assigned to actors."""
    data = {"actions": [], "conditions": [], "mentions": [], "outcomes": [], "votes": []}
    operative = False
    for i, page in enumerate(pages, 1):
        text = normalize(page.get_text_bounded())
        if not text:
            data.setdefault("unread", []).append(i)
        if CONDITION.search(text):
            data["conditions"].append(i)
        for m in PRICE.finditer(text):
            if re.search(r"[\d+−-] $", text[:m.start()]):
                continue
            cents = int(m[1].replace(" ", ""))*100 + int(m[2] or 0)
            data["mentions"].append((i, cents, bool(locate(page, m[0]))))
        if "DÉCIDE" in text:
            operative = True
            text = text.partition("DÉCIDE")[2]
        if operative:
            before, sep, _ = text.partition("VOTANTS")
            data["actions"].extend((i, m.lastgroup) for m in ACTIONS.finditer(before))
            operative = not sep
        for match in OUTCOME.finditer(text):
            if locate(page, match[0]):
                data["outcomes"].append((i, match[0]))
        if "VOTANTS" in text:
            rows = vote(page)
            if rows:
                data["votes"].append((i, {k: v[0] for k, v in rows.items()}))
    return data


MONTHS = "janvier février mars avril mai juin juillet août septembre octobre novembre décembre".split()
MONTH = re.compile(r"\b(" + "|".join(MONTHS) + r") (\d{4})\b", re.I)


def schedule(page):
    """Check a dated list against its printed annual amount. Never repair dates."""
    text = normalize(page.get_text_bounded()).partition("VOTANTS")[0]
    sections = re.split(r"\bArticle \d+ : ", text)[1:]
    totals = [s for s in sections if "exercice" in s and PRICE.search(s)]
    lists = [s for s in sections if len(MONTH.findall(s)) >= 2]
    if len(totals) != 1 or len(lists) != 1 or totals[0] == lists[0]:
        return None
    periods = re.findall(r"exercice (\d{4})\b", totals[0])
    principal = list(PRICE.finditer(totals[0]))
    rows = list(MONTH.finditer(lists[0]))
    if (len(periods) != 1 or len(principal) != 1 or len(PRICE.findall(lists[0])) != len(rows)
            or not locate(page, totals[0])):
        return None

    def cents(match):
        return int(match[1].replace(" ", ""))*100 + int(match[2] or 0)

    year, total = int(periods[0]), cents(principal[0])
    values, issues = [], set()
    for i, date in enumerate(rows):
        end = rows[i+1].start() if i+1 < len(rows) else len(lists[0])
        entry = lists[0][date.start():end]
        prices = list(PRICE.finditer(entry))
        if len(prices) != 1 or not locate(page, entry[:prices[0].end()]):
            return None
        month = MONTHS.index(date[1].lower()) + 1
        amount = cents(prices[0])
        if int(date[2]) != year:
            issues.add("outside_year")
        if values and (int(date[2]), month) <= values[-1][:2]:
            issues.add("order")
        rate = re.findall(r"(?<![\d.,])(\d+)\s*%", entry)
        if "%" in entry and len(rate) != 1:
            return None
        if rate and amount*100 != total*int(rate[0]):
            issues.add("percentage")
        values.append((int(date[2]), month, amount))
    if sum(v[2] for v in values) != total:
        issues.add("sum")
    return dict(year=year, total=total, rows=values, issues=sorted(issues))


def uncovered(pages, facts):
    """Offsets in normalized text before the vote. Private review queue, not proof.

    Merge overlapping evidence (a decision and its amount often share a span).
    Return offsets rather than copying the narrative, which may contain names.
    """
    gaps = []
    for i, page in enumerate(pages, 1):
        if i == 1:  # administrative cover reviewed separately
            continue
        text = normalize(page.get_text_bounded()).partition("VOTANTS")[0]
        spans = []
        for f in facts:
            proof = f["evidence"]
            quote = normalize(proof["excerpt"])
            if proof["page"] == i and quote and text.count(quote) == 1:
                start = text.index(quote)
                spans.append((start, start+len(quote)))
        cursor = 0
        for start, end in sorted(spans) + [(len(text), len(text))]:
            if start > cursor and text[cursor:start].strip():
                gaps.append(dict(page=i, start=cursor, end=start))
            cursor = max(cursor, end)
    return gaps


def ceiling_alerts(article, fields):
    """Flag reuse of an explicit ceiling as an unqualified price. No rewriting."""
    def mentions(text):
        text = normalize(text).lower()
        for m in PRICE.finditer(text):
            before, after = text[:m.start()], text[m.end():]
            limit = (re.search(r"(?:jusqu'à|au plus|maximum de|plafonn[ée]+ à|plafond de|maximal[e]? de) $", before)
                     or re.match(r" (?:au )?maximum\b", after))
            yield int(m[1].replace(" ", ""))*100 + int(m[2] or 0), bool(limit)

    caps = {n for n, limit in mentions(article) if limit}
    return [(field, n) for field, text in fields.items() if text
            for n, limit in mentions(text) if n in caps and not limit]
