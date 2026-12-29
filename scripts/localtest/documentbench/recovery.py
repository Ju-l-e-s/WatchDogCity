"""Private, offline drafts for a narrow municipal grant layout. No approval path."""
import hashlib
import json
import re
import sys
from pathlib import Path

from evidence import locate
from measure import normalize
from relations import first_instalment, vote
from signals import CONDITION, uncovered


class Hold(ValueError):
    """No complete interpretation for this family."""


def require(ok, reason):
    if not ok:
        raise Hold(reason)


def passage(page, number, quote):
    require(locate(page, quote), "missing or ambiguous passage")
    return dict(page=number, excerpt=quote)


# Consume the entire formal part, including the end of the page. Extra
# conditions, other operations and incorporation of an annex require review.
AUTHORITY = r"Article 2 : D'autoriser Monsieur le Maire, ou son représentant, à signer tout acte affér[ae]nt\."
FORMAL = re.compile(
    r"Ceci étant exposé, il vous est demandé, Mesdames, Messieurs, de bien vouloir, "
    r"si tel est votre avis, adopter les termes de la délibération suivante : "
    r"Le Conseil municipal, ENTENDU le rapport de présentation VU "
    r"(?:le Code général des collectivités territoriales et notamment le premier alinéa de l'article L\.2311-7"
    r"|le premier alinéa de l'article L\.2311-7 du Code général des collectivités territoriales) "
    r"VU la loi N° 92\.125 du 6 février 1992 relative à l'administration "
    r"(?:de la République dite ATR|territoriale) "
    r"(?P<signature>CONSIDÉRANT que le versement de cette subvention (?:est|sera) subordonné "
    r"à la signature (?:préalable )?d'une convention consultable au sein "
    r"(?:des services municipaux de la Ville|du service municipal Vie associative et citoyenne)) "
    r"DÉCIDE (?P<award>Article 1 : D'attribuer une subvention exceptionnelle de "
    r"(?P<amount>[1-9]\d*(?: \d{3})*(?:,\d\d)?) € à l'association "
    r"(?P<party>[^\W\d_]+(?:[ '–-]+[^\W\d_]+){0,12})\.) "
    rf"(?P<authority>{AUTHORITY}) "
    r"(?P<account>Article 3 : D'imputer cette subvention sur le budget principal "
    r"(?:de l'exercice (?P<year>\d{4}) )?de la Ville, chapitre (?P<chapter>\d+), article (?P<code>\d+)\.)"
)
DATE = r"\d{1,2} [a-zéû]+ \d{4}"
MATERIAL = re.compile(
    r"€|\b(?:euros?|convention|annexe\w*|verse\w*|pai\w*|éché\w*|règlemen\w*|plafond|"
    r"délai|sous réserve|avant le|exigible|dans les|jours?|mois|tranches?|échelonn\w*|justificatif\w*|condition\w*|signature|subvention\w*|"
    r"obligatoire|doit|devra|exige\w*|préalable|fonds|accord|réservé\w*|obtenir|pièces?|engage à|"
    r"article \d|décide|considérant|au plus tard|rembours\w*|acompte|solde)\b", re.I)


def matches_association(title, party):
    # A title may abbreviate an institutional name. Always render the full
    # name printed in article 1. This similarity is not proof of identity.
    prefix = r"ATTRIBUTION D'UNE SUBVENTION EXCEPTIONNELLE [ÀA] L'ASSOCIATION (?:DU )?"
    m = re.fullmatch(prefix + "(.+)", title.replace("\x02", ""))
    words = party.upper().replace("–", "-").split()
    if not m:
        return False
    return m[1] == " ".join(words) or any(
        m[1] == "".join(w[0] for w in words[:i]) + " " + " ".join(words[i:])
        for i in range(2, len(words)))


def extract_context(intro, party):
    """Short unambiguous grant narratives only. Quote rather than infer a purpose."""
    report = re.fullmatch(r"(?:Monsieur|Madame) [^.:]{1,90} expose : (.+)", intro)
    require(report, "unresolved purpose")
    text = report[1]
    require(text.startswith(("L'association " + party + " ", "L'association du " + party + " "))
            and text.count("subvention exceptionnelle") == 1
            and not material_clause(text.replace("subvention exceptionnelle", ""))
            and not re.search(r"@|https?:|\b(?:Mme|Monsieur|Madame|M\.) |\d{5}", text), "ambiguous narrative")
    # Keep the short account verbatim, omitting only the opening description.
    _, sep, quote = text.partition(". ")
    require(sep and "subvention exceptionnelle" in quote and len(quote.encode()) < 490, "long narrative")
    return "Selon l’exposé, « " + quote + " »", quote, None


def purpose(intro, m, redacted):
    # Only use a purpose supported by both the event and the City's statement.
    event = re.search(
        r"L'association " + re.escape(m["party"]) +
        r" a célébré ses ([a-z -]+) années d'existence le (" + DATE +
        r") par l'organisation d'une fête à l'échelle du quartier\. La Ville de Bègles souhaite "
        r"apporter son soutien à l'association par l'attribution d'une subvention exceptionnelle "
        r"permettant à l'association de soutenir les frais engagés pour l'organisation de ce temps fort\.$", intro)
    if event:
        subject = "ATTRIBUTION D'UNE SUBVENTION EXCEPTIONNELLE À L'ASSOCIATION " + m["party"].replace("–", "-").upper()
        label = "L’aide concerne les frais de la fête de quartier du " + event[2] + " organisée pour les " + event[1] + " ans de l’association"
    else:
        event = re.search(
            r"En (\d{4}), le ([^,.]+) fête ses (\d+) ans\. À cette occasion, la Ville de Bègles souhaite "
            r"saluer son action et lui témoigner sa reconnaissance en lui attribuant une subvention exceptionnelle de "
            + re.escape(m["amount"]) + r" €, destinée à soutenir ses activités et les événements prévus dans le cadre de cet anniversaire\.$", intro)
        if not event:
            return extract_context(intro, m["party"])
        require(m["party"].startswith(event[2] + " "), "unresolved beneficiary")
        subject = f"SUBVENTION EXCEPTIONNELLE POUR LES {event[3]} ANS DU {event[2].upper()}"
        label = "L’aide soutient les activités de l’association et les événements prévus pour ses " + event[3] + " ans"
    # This screen routes obvious secondary obligations to review. It cannot
    # certify a narrative paragraph by absence of keywords.
    background = intro[:event.start()].strip()
    require((redacted or re.fullmatch(r"(?:Monsieur|Madame) [^.:]{1,90} expose : .+", background))
            and not material_clause(background), "unresolved clause in preamble")
    return label, event[0], subject


# Corpus annotations are not municipal evidence. Strip only complete suffixes,
# keep the unmodified text pages for every rectangle and every quotation.
BANNER = " COPIE EXPURGÉE POUR TEST DOCUMENTAIRE - NON OFFICIELLE"
REPORT = " Rapport de présentation (identité du rapporteur expurgée)."
CERT = " Zone de certification et signatures expurgée."


def material_clause(text):
    return MATERIAL.search(text) or CONDITION.search(text)


def ballot(page, number, last, date):
    counts = vote(page)
    require(counts and set(counts) <= {"Pour", "Votants", "Décision", "Non-participation"}
            and counts["Décision"][0] == "ADOPTÉE À L'UNANIMITÉ", "unsupported vote")
    n = counts["Votants"][0]
    header = f"VOTANTS : {n} VOIX Pour {n}"
    adopted = counts["Décision"][0]
    non = counts.get("Non-participation", (None,))[0]
    require(0 < n <= 60 and (non is None or 0 < non <= 60-n), "unsupported participation")
    label = ("Ne participe" if non == 1 else "Ne participent") + f" pas au vote {non}"
    table = last[last.index("VOTANTS"):]
    require(table.startswith(header + " " + (label if non else adopted))
            and not MATERIAL.search(table) and len(re.findall(r"(?i)\bvote\b", table)) == int(non is not None)
            and table.split(adopted)[1].startswith(" Fait et délibéré le " + date + " "), "unresolved vote scope")
    refs = dict(vote=passage(page, number, header), result=passage(page, number, adopted))
    if non:
        refs["non"] = passage(page, number, label)
    return n, non, refs


def inventory(pages):
    require(len(pages) in (2, 3), "unsupported page count")
    texts = [normalize(p.get_text_bounded()) for p in pages]
    cover, body, last = texts[0], texts[1], texts[-1]
    require(sum(s.count("VOTANTS") for s in texts) == 1 and not any("REJETÉE" in s for s in texts),
            "missing, multiple or rejected vote")
    if len(pages) == 2:
        body, _, rest = body.partition(" VOTANTS :")
        require(rest, "incomplete vote")
        last = "VOTANTS :" + rest
    redacted = all(s.endswith(BANNER) for s in (cover, body, last))
    if redacted:
        require(body.endswith(REPORT + BANNER), "unrecognized redaction")
        body = body.removesuffix(REPORT + BANNER)
        last = last.removesuffix(BANNER).removesuffix(" [Identités expurgées]").removesuffix(CERT)
    require(body.count("Ceci étant exposé") == 1 and last.count("VOTANTS") == 1, "incomplete reading")
    meeting = re.search(r"SÉANCE DU (" + DATE + r") _+ DÉLIBÉRATION N°(\d{4}_\d+) OBJET : ", cover)
    require(cover.count("OBJET :") == 1 and meeting and meeting[1].endswith(meeting[2][:4]), "missing meeting identity")
    title = cover[meeting.end():].split(" L'an ")[0].split(" Le " + meeting[1])[0]
    if redacted:
        title = title.split(" 1 Séance du " + meeting[1])[0]
    require(not MATERIAL.search(cover.replace(title, "", 1)), "unexpected cover clause")
    n, non, refs = ballot(pages[-1], len(pages), last, meeting[1])
    continuation = last.split("VOTANTS")[0].strip()
    advance = first_instalment(pages[1])
    if advance:
        require(len(pages) == 3, "unsupported article layout")
        g = instalment(pages, body, continuation, title, advance)
    else:
        require(not continuation, "unresolved last page")
        g = exceptional(pages, body, title, redacted)
    g["evidence"].update(refs)
    return dict(g, number=meeting[2], voters=n, non=non)


def instalment(pages, body, continuation, title, advance):
    year, amount = advance["granted"]
    prev, base = advance["reference"]
    party = advance["beneficiary"]
    proposal, reference, award = advance["passages"]
    require(title == f"1ER VERSEMENT DE LA SUBVENTION AU {party.upper()}, ÉTABLISSEMENT PUBLIC DE LA VILLE DE BÈGLES, AU TITRE DE L'ANNÉE {year}",
            "inconsistent subject")
    motive = f"continuer à fonctionner avant l'adoption du Budget Primitif {year}, " + proposal
    require(motive + " Ceci étant exposé" in body and reference + " " + award in body, "unresolved purpose or clause")
    # Inspect the unprojected narrative and citations separately. A VU
    # mentioning an earlier convention is not a new payment condition.
    prefix, _, _ = body.partition(motive)
    intro, _, beneficiary = prefix.rpartition("Afin de permettre à l'établissement public du ")
    require(re.fullmatch(re.escape(party) + r"(?: \([A-Z.]{2,20}\))?, de pouvoir ", beneficiary),
            "inconsistent beneficiary or ambiguous motive")
    history = body.split(proposal)[1].split(reference)[0]
    # Do not silently drop another monetary provision in the visas.
    require(body.count(proposal) == body.count(reference) == body.count(award) == 1, "duplicate provision")
    context = re.sub(r"\b(?:fonds publics|subvention de fonctionnement d'équilibre annuelle|"
                     r"versement d'une subvention d'équilibre|convention de Services Partagés)\b", "", intro + history)
    require(not material_clause(context), "unresolved clause in preamble")
    require(body.endswith(" 2"), "unrecognized footer")
    remainder = body[:-2].split(award)[1].strip()
    require(bool(remainder) != bool(continuation), "unresolved article boundaries")
    page = 2 if remainder else 3
    tail = re.fullmatch(rf"({AUTHORITY}) (Article 3 : De prévoir et prélever ces (?:dépenses|crédits) "
                        rf"sur le chapitre (\d+), article (\d+) du budget principal {year} de la Ville\.)",
                        remainder or continuation)
    require(tail, "unsupported authority or appropriation")
    refs = {key: passage(pages[1], 2, quote) for key, quote in
            (("award", award), ("reference", reference), ("ratio", proposal), ("purpose", motive))}
    refs.update(authority=passage(pages[page-1], page, tail[1]), account=passage(pages[page-1], page, tail[2]))
    cents, prior = (int(s.replace(" ", ""))*100 for s in (amount, base))
    require(0 < cents < prior <= 10**15, "invalid principal")
    return dict(party=party, year=year, cents=cents, chapter=tail[3], code=tail[4], evidence=refs,
                reference=dict(cents=prior, period=prev, category="SUBVENTION", role="MONTANT"),
                purpose=f"Ce premier versement vise à assurer la continuité du fonctionnement avant l’adoption du budget primitif {year}")


def exceptional(pages, body, title, redacted):
    if len(pages) == 3:
        require(body.endswith(" 2"), "unrecognized footer")
        body = body[:-2]
    intro, formal = body.split("Ceci étant exposé")
    m = FORMAL.fullmatch("Ceci étant exposé" + formal)
    require(m and len(m["party"]) <= 90, "unresolved operative text")
    label, event, subject = purpose(intro.strip(), m, redacted)
    require(title == subject or matches_association(title, m["party"]), "inconsistent subject")
    refs = {k: passage(pages[1], 2, m[k]) for k in ("signature", "award", "authority", "account")}
    refs["purpose"] = passage(pages[1], 2, event)
    whole, _, fraction = m["amount"].replace(" ", "").partition(",")
    cents = int(whole)*100 + int(fraction or 0)
    require(0 < cents <= 10**15 and cents % 100 == 0, "unsupported headline precision")
    return dict(party=m["party"], cents=cents, year=m["year"], chapter=m["chapter"],
                code=m["code"], purpose=label, evidence=refs)


VERSION = "grant-v3"


def grant_indicators(facts):
    """Only for this reader's single outbound grant. Never select by amount."""
    grants = [f for f in facts if "money" in f and f["status"] != "CONSTATE"]
    require(len(grants) == 1, "ambiguous principal")
    grant = grants[0]
    money = grant["money"]
    cents = money["cents"]
    require(grant["kind"] == "FINANCE" and grant["status"] == "ADOPTE"
            and grant["audience"] == "BRIEF" and money["category"] == "SUBVENTION"
            and money["role"] == "MONTANT" and type(cents) is int
            and 0 < cents <= 10**15 and cents % 100 == 0, "unsupported principal")
    return dict(topic_tag="Budget", budget_type="DÉPENSE", budget_impact=cents//100)


def project(g):
    """One operation. Its existing money fact ID suffices as the local key."""
    amount = f"{g['cents']//100:,}".replace(",", " ") + " €"
    advance = "reference" in g
    party = g["party"] if advance else "l’association " + g["party"]
    power = "Le maire ou son représentant est autorisé à signer les actes correspondants"
    period = " de l’exercice " + g["year"] if g["year"] else ""
    account = f"Imputation au budget principal{period}, chapitre {g['chapter']}, article {g['code']}"
    vote_label = f"Adoption à l’unanimité des {g['voters']} votants"
    money = dict(cents=g["cents"], category="SUBVENTION", role="MONTANT")
    if g["year"]:
        money["period"] = g["year"]

    def fact(key, kind, audience, status, label, ref=None, **extra):
        return dict(id=key, kind=kind, audience=audience, status=status, label=label,
                    evidence=g["evidence"][ref or key], **extra)

    if advance:
        prior = g["reference"]
        money["basis"] = "premier versement"
        title = f"Premier versement sur la subvention {g['year']} au {party}"
        decision = f"Le conseil municipal accorde au {party} un premier versement à valoir sur la subvention {g['year']}"
        qualifier = f"Le montant correspond au quart de la référence {prior['period']}"
        summary = f"Le conseil municipal accorde au {party} un premier versement de {amount} à valoir sur la subvention {g['year']}. {qualifier}."
        facts = [
            fact("decision", "DECISION", "BRIEF", "ADOPTE", decision, "award"),
            fact("award", "FINANCE", "BRIEF", "ADOPTE", "Montant accordé", money=money),
            fact("ratio", "OTHER", "BRIEF", "CONSTATE", qualifier),
            fact("reference", "FINANCE", "SITE", "CONSTATE", "Référence du budget primitif et supplémentaire", money=prior)]
    else:
        decision = "Le conseil municipal attribue une subvention exceptionnelle à " + party
        trigger = "Le versement est subordonné à la signature d’une convention"
        title = "Subvention exceptionnelle à " + party
        summary = f"Le conseil municipal attribue une subvention exceptionnelle de {amount} à {party}. {trigger}."
        facts = [
            fact("decision", "DECISION", "BRIEF", "ADOPTE", decision, "award"),
            fact("award", "FINANCE", "BRIEF", "ADOPTE", "Subvention accordée", money=money),
            fact("signature", "CONDITION", "BRIEF", "CONDITIONNEL", trigger, financial_fact_id="award")]
    facts += [
        fact("purpose", "OTHER", "ARTICLE", "CONSTATE", g["purpose"]),
        fact("authority", "DECISION", "ARTICLE", "AUTORISE", power),
        fact("account", "OTHER", "SITE", "ADOPTE", account),
        fact("result", "OTHER", "SITE", "ADOPTE", "Adoption à l’unanimité"),
        fact("vote", "VOTE", "SITE", "ADOPTE", f"Vote du conseil ({g['voters']} votants)",
             vote={"for": g["voters"], "against": None, "abstain": None})]
    if g["non"] is not None:
        plural = "s" if g["non"] > 1 else ""
        facts.append(fact("non", "OTHER", "SITE", "CONSTATE", f"{g['non']} non-participation{plural} au vote"))
    context = g["purpose"] if g["purpose"].endswith("»") else g["purpose"] + "."
    # The account is a cited SITE fact. No separate citizen effect extracted.
    return dict(title=title, summary=summary + " " + context,
                analysis_data=dict(contexte=context, decision=summary + " " + power + ".",
                                   impacts=None, points_debattus=None),
                **grant_indicators(facts), acronyms={}, budget_note="",
                budget_breakdown=[], budget_changes=[], disagreements=None,
                vote=dict(has_vote=True, pour=g["voters"], contre=None, abstention=None),
                key_points=[summary, vote_label], critical_facts=facts)


def recover(raw):
    import pypdfium2 as pdf
    import pypdfium2.raw as api
    with pdf.PdfDocument(raw) as doc:
        require(len(doc) in (2, 3) and not doc.count_attachments(), "unsupported document or annex")
        texts = []
        for i, page in enumerate(doc):
            text = page.get_textpage()
            count = text.count_chars()
            require(0 < count <= 20000 and not api.FPDFPage_GetAnnotCount(page), "annotation or unread page")
            # The roster and signature block contain discretionary breaks.
            # Require both PDFium reads to agree on the entire operative page.
            if i == 1:
                full = text.get_text_range(index=0, count=count)
                operative = full.partition("VOTANTS")[0]
                require(len(full) == count and normalize(operative) == normalize(text.get_text_bounded().partition("VOTANTS")[0])
                        and not re.search(r"[\ufffd\ufffe\x00-\x08]", operative), "incomplete text layer")
            for obj in page.get_objects():
                if obj.type in (api.FPDF_PAGEOBJ_TEXT, api.FPDF_PAGEOBJ_PATH):
                    continue
                require(i == len(doc)-1 and obj.type == api.FPDF_PAGEOBJ_IMAGE, "unread visual content")
                marks = locate(text, "ADOPTÉE À L'UNANIMITÉ")
                require(marks and obj.get_bounds()[3] < min(b for _, b, _, _ in marks), "image near vote")
            texts.append(text)
        g = inventory(texts)
        candidate = project(g)
        gaps = uncovered(texts, candidate["critical_facts"])
    return dict(sha256=hashlib.sha256(raw).hexdigest(), version=VERSION, number=g["number"],
                pending_review=["narrative_context", "visual_completeness", "final_candidate"],
                unknown=["payment_deadline", "execution"] + (
                    ["annual_grant", "remaining_schedule"] if "reference" in g else ["payment_mode", "ceiling_revision"]),
                uncovered=gaps, candidate=candidate)


def check(raw, packet):
    # Exact regeneration protects this closed projection, not arbitrary prose.
    require(json.dumps(recover(raw), sort_keys=True) == json.dumps(packet, sort_keys=True),
            "different source, evidence or projection")


def check_deadline(pages, facts):
    """Single clause probe for the metropolitan grant family. Never clears a file."""
    clause = re.compile(
        r"Article \d+ - JUSTIFICATIFS La Commune bénéficiaire s'engage à fournir dans les "
        r"[\w -]+ mois suivant la fin de la réalisation de l'investissement "
        r"\(du projet s'il se réalise sur une seule année ou de la phase réalisée\) :")
    matches = [(i, m[0]) for i, p in enumerate(pages, 1)
               for m in clause.finditer(normalize(p.get_text_bounded()))]
    require(len(matches) == 1, "unresolved deadline")
    i, quote = matches[0]
    passage(pages[i-1], i, quote)
    require(len({f["id"] for f in facts}) == len(facts), "ambiguous fact identity")
    grants = [f for f in facts if f.get("money", {}).get("category") == "SUBVENTION"]
    require(len(grants) == 1, "ambiguous grant")
    grant = grants[0]
    require(grant["money"]["role"] == "PLAFOND" and grant["kind"] == "FINANCE"
            and grant["audience"] in ("ARTICLE", "BRIEF", "SITE"), "wrong operation")
    proof = grant["evidence"]
    require(1 <= proof["page"] <= len(pages), "invalid grant page")
    passage(pages[proof["page"]-1], proof["page"], proof["excerpt"])
    amount = re.search(r"montant de subvention de (\d[ \d]*) €", normalize(proof["excerpt"]))
    require(amount and int(amount[1].replace(" ", ""))*100 == grant["money"]["cents"], "wrong amount")
    linked = [f for f in facts if f.get("financial_fact_id") == grant["id"]
              and f["kind"] == "CONDITION" and f["status"] == "CONDITIONNEL"
              and f["audience"] in ("ARTICLE", "BRIEF", "SITE")
              and f["evidence"]["page"] == i and normalize(f["evidence"]["excerpt"]) == quote
              and normalize(f["label"]) == quote]
    require(len(linked) == 1, "missing or distorted documentary deadline")


if __name__ == "__main__":
    json.dump(recover(Path(sys.argv[1]).read_bytes()), sys.stdout, ensure_ascii=False)
