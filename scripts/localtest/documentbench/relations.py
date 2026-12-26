"""Offline probes for two known layouts. Never approve a fiche from these hits."""
import re

from evidence import locate
from measure import normalize


def aligned(left, right):
    """Same first line, value to the right, no other line in the value."""
    if not left or not right:
        return False
    top = max(t for _, _, _, t in left)
    return (max(r for _, _, r, _ in left) < min(l for l, _, _, _ in right)
            and all(abs(t - top) <= 3 for _, _, _, t in right))


def price_row(page, excerpt):
    """Locate both parts of a quoted label | price in this two-column layout."""
    label, _, amount = normalize(excerpt).partition(" | ")
    if not label or "|" in label or not re.fullmatch(r"\d{1,3}(?: \d{3})*,\d\d €", amount):
        return None
    text = normalize(page.get_text_bounded())
    # No suffix of a larger amount, no skipped row between cells.
    if not re.search(r"(?<!\S)" + re.escape(label + " " + amount) + r"(?!\S)", text):
        return None
    left, right = locate(page, label), locate(page, amount)
    if aligned(left, right):
        return left, right


ROW = re.compile(r"\b(Pour|Contre|Abstentions|Ne participe(?:nt)? pas au vote) (\d+)\b")
RESULT = re.compile(r"ADOPTÉE À (?:LA MAJORITÉ|L'UNANIMITÉ)\b")


def vote(page):
    """Read counts from a single vote table. Keep absent fields absent."""
    text = normalize(page.get_text_bounded())
    header = re.search(r"\bVOTANTS : (\d+) VOIX\b", text)
    end = RESULT.search(text)
    if (not header or not end or header.end() >= end.start()
            or text.count("VOTANTS") != 1 or text.count("ADOPTÉE") != 1
            or re.search(r"(?i)ne participe(?:nt)? pas au vote", text[end.end():])):
        return None
    bottom = locate(page, end.group())
    head = locate(page, header.group())
    if not bottom or not head:
        return None
    prev = min(b for _, b, _, _ in head)
    rows = {}
    column = None
    section = text[header.end():end.start()]
    for m in ROW.finditer(section):
        label, count = m.groups()
        key = "Non-participation" if label.startswith("Ne ") else label
        boxes = locate(page, m.group())
        if key in rows or len(boxes) < 2 or not aligned(boxes[:-1], boxes[-1:]):
            return None
        l, b, r, t = boxes[-1]
        if (max(y for _, _, _, y in boxes) >= prev
                or min(y for _, y, _, _ in boxes) <= max(y for _, _, _, y in bottom)):
            return None
        if column is not None and abs((l + r) / 2 - column) > 3:
            return None
        column, prev = (l + r) / 2, min(y for _, y, _, _ in boxes)
        rows[key] = int(count), boxes
    # Names can follow counts. Never return them or ignore another number.
    if re.search(r"\d|\b(?:Pour|Contre|Abstentions|Ne participe(?:nt)?)\b", ROW.sub("", section)):
        return None
    total = int(header.group(1))
    if ("Pour" not in rows or total == 0
            or sum(v for k, (v, _) in rows.items() if k != "Non-participation") != total
            or ("UNANIMITÉ" in end.group() and rows.get("Contre", (0,))[0] > 0)):
        return None
    return {"Votants": (total, head), **rows, "Décision": (end.group(), bottom)}


def first_instalment(page):
    """Known wording only. Require independent support for the prior grant and ratio."""
    text = normalize(page.get_text_bounded())
    amount = r"(\d{1,3}(?: \d{3})*) €"
    proposal = (r"il vous est proposé de voter un 1er versement qui correspond à un quart du montant de la subvention "
                r"qui lui a été allouée par délibération au moment du vote du Budget "
                r"Primitif de l'année (\d{4})\.")
    base = (r"CONSIDÉRANT le montant de " + amount
            + r" attribué au ([^.;]{1,90}) lors du Budget Primitif et supplémentaire (\d{4})")
    decision = (r"DÉCIDE Article 1 : D'accorder au ([^,;]{1,90}), établissement public "
                r"de la Ville de Bègles, un 1er versement à valoir sur la subvention "
                r"(\d{4}), de " + amount + r"\.")
    matches = [list(re.finditer(pattern, text)) for pattern in (proposal, base, decision)]
    if text.count("DÉCIDE") != 1 or any(len(group) != 1 for group in matches):
        return None
    (p,), (b,), (d,) = matches
    if not p.end() <= b.start() < b.end() <= d.start():
        return None
    previous, party, year = b.groups()
    beneficiary, target, payment = d.groups()
    if (party.replace(", ", " ") != beneficiary or p[1] != year
            or int(year) + 1 != int(target)
            or int(previous.replace(" ", "")) != 4 * int(payment.replace(" ", ""))):
        return None
    boxes = [locate(page, match.group()) for match in (p, b, d)]
    if all(boxes):
        return dict(beneficiary=beneficiary, reference=(year, previous),
                    granted=(target, payment), boxes=boxes,
                    passages=(p[0], b[0], d[0]))
