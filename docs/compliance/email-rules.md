# Cold email rules by country

**This is not legal advice.** It is the builder's reading of public sources, checked on 2026-11-16, to set each target country's starting email mode (CO-025). The company legal forms that `companies_only` relies on were checked on 2026-11-17 (CO-048). Laws and guidance change. Where a source could not be read or the rule was unclear, the mode is `off`.

**The scope is the email-marketing rule only** (the ePrivacy-style "may I send unsolicited commercial email?" rule). Where a named person's address is used, data-protection law (GDPR, UK GDPR) also applies: a lawful basis, telling the person where their address came from, and honouring objections. The bot's opt-out and suppression handling serves both.

## How the modes are used

| Mode | Meaning | What the bot does (CO-012) |
|---|---|---|
| `on` | Unsolicited business email is allowed on an opt-out basis to any business address | Sends to any identity of a lead |
| `published_only` | Allowed when the business itself published the address and the message relates to its business | Sends only to identities marked `published` |
| `companies_only` | Allowed to incorporated companies, not to sole traders, partnerships or individuals | Sends only to a role address (`info@`, `sales@`, …) at a business lead's own domain, and only when the lead's name ends with one of its country's company legal forms (CO-048). Sends nothing in a country without a list |
| `off` | Prior consent is required, or the rule is unclear | Never sends |

**Existing databases are not changed by this review.** `SeedCountries` inserts missing rows only, so a database created before CO-025 keeps the modes it already has. To apply a mode from this document, change it in **Settings → Countries** and paste the section link into the note.

Sources were read on 2026-11-16 unless a section says otherwise. Several official portals refuse automated reading (bot challenges, or pages that need JavaScript). Where that blocked the primary source, the section says so and the mode is `off`.

### How `companies_only` recognises a company

The address rule alone cannot tell a company from a sole trader, and the six countries whose legal reading is `companies_only` protect sole traders like private individuals. So since CO-048 the bot also needs the lead's name to **end with a legal form that, in the lead's country, only a company (a legal person) can carry**: `Ltd` in the United Kingdom, `AB` in Sweden, `d.o.o.` in Croatia, and so on. Each country's section lists its forms and the official source they were checked against. A form also open to sole traders, or whose status was unclear, is left out.

- **Only the last word counts**, ignoring case and trailing punctuation. `Example Dental Ltd.` passes in the United Kingdom. An earlier word may be an ordinary one, so `Limited Edition Barbers`, `Marie et sa fille` ("sa" means "her") and `Fish As You Like` do not pass, and neither does a form written first, such as `AB Example` or `SARL Example`. Those companies are skipped, which errs on the safe side.
- **Lists are per country.** `Ltd` does not count in France, and `AB` does not count in Finland.
- **A lead without a form is never emailed** in a `companies_only` country. The send is refused with the reason `country_mode`, and the enrolment ends. Names taken from map data often carry no legal form, so expect most leads in these countries to be skipped.

**`companies_only` works only for the countries listed here: GB, SE, NO, FI, FR and HR. Elsewhere it sends nothing.** Using it in another country first needs that country's list, checked against an official source, added to the code and to this document.

## Tier 1

### United States (US)

**Rule.** The CAN-SPAM Act lets anyone send commercial email without prior consent, as long as the message is honest and the recipient can opt out. The FTC states: "The law makes no exception for business-to-business email."

**Who it covers.** Companies: yes, opt-out. Sole traders and partnerships: yes, opt-out. Named individuals at a company: yes, opt-out.

**Every message must contain.** Accurate header information and a subject line that matches the content; a clear statement that the message is an ad; a valid physical postal address; a clear way to opt out, honoured within 10 business days.

**Primary source.** FTC, [CAN-SPAM Act: A Compliance Guide for Business](https://www.ftc.gov/business-guidance/resources/can-spam-act-compliance-guide-business), read 2026-11-16.

**Mode: `on`.** US law is opt-out for all recipients, business addresses included. This is the CO-004 default, confirmed.

### Canada (CA)

**Rule.** CASL s.6(1) prohibits sending a commercial electronic message unless the recipient has consented, expressly or impliedly. Consent is implied by s.10(9)(b) when "the person to whom the message is sent has conspicuously published, or has caused to be conspicuously published, the electronic address to which the message is sent, the publication is not accompanied by a statement that the person does not wish to receive unsolicited commercial electronic messages at the electronic address and the message is relevant to the person's business, role, functions or duties in a business or official capacity."

**Who it covers.** The same rule for everyone, companies, sole traders and named individuals alike: no message without consent, and a published business address with a relevant message counts as implied consent.

**Every message must contain** (s.6(2)). Information identifying the sender and anyone they send on behalf of; contact information valid for at least 60 days; an unsubscribe mechanism under s.11(1).

**Primary source.** Justice Laws Website, [Canada's Anti-Spam Legislation, S.C. 2010, c. 23](https://laws-lois.justice.gc.ca/eng/acts/E-1.6/), current consolidation (XML), ss. 6 and 10(9), read 2026-11-16.

**Mode: `published_only`.** Section 10(9)(b) is exactly the published-address rule. The bot must also keep each message relevant to the recipient's business. This is the CO-004 default, confirmed.

### Australia (AU)

**Rule.** The Spam Act 2003 s.16 prohibits unsolicited commercial electronic messages, meaning messages sent without consent. Schedule 2 clause 4(1) says consent "may not be inferred from the mere fact that the relevant electronic address has been published". Clause 4(2) makes an exception for an address that has been "conspicuously published", where publication was reasonably with the holder's agreement and carries no "no unsolicited messages" statement. Consent is then taken to exist "so long as the messages are relevant to … the work-related business, functions or duties" of the person, or to the office, position, function or role behind a role address.

**Who it covers.** Employees, directors, partners, sole traders ("a particular self-employed individual") and role addresses are all covered by the same published-address exception. Nothing is allowed without consent or that exception.

**Every message must contain.** s.17: clear and accurate identification of who authorised the message, and how to contact them (valid for at least 30 days). s.18: a functional unsubscribe facility, presented clearly and conspicuously.

**Primary source.** Federal Register of Legislation, [Spam Act 2003](https://www.legislation.gov.au/C2004A01214/latest/text), Schedule 2 clause 4 and ss.16–18, read 2026-11-16. The "latest" page served only the table of contents, which lists the same clause heading. The text quoted here comes from the [compilation of 10 March 2016](https://www.legislation.gov.au/C2004A01214/2016-03-10/2016-03-10/text/original/epub/OEBPS/document_1/document_1.html). The ACMA's own pages did not load.

**Mode: `published_only`.** Clause 4(2) is the published-address rule, with a strict relevance condition. This is the CO-004 default, confirmed. The owner should glance at the current compilation, because the full text read here is the 2016 one.

### New Zealand (NZ)

**Rule.** The Unsolicited Electronic Messages Act 2007 allows commercial electronic messages only with express, inferred or deemed consent. The Department of Internal Affairs (DIA), the regulator, explains deemed consent: "if: an electronic address is conspicuously published by a person in a business or official capacity, and it is not accompanied by a message that the address-holder does not want to receive unsolicited commercial electronic messages, and the message that is sent is relevant to the business, role, functions or duties of the person in their business or official capacity, consent is deemed to exist."

**Who it covers.** The same consent rule for companies, sole traders and named individuals; a published business address with a relevant message is deemed consent.

**Every message must contain.** The DIA's three steps: consent, then "Identify" (accurate sender information), then "Unsubscribe" (a functional unsubscribe facility).

**Primary source.** DIA, [Spam: Frequently asked questions](https://www.dia.govt.nz/Spam-Frequently-Asked-Questions) and [Three steps](https://dia.govt.nz/Spam-Three-Steps), read 2026-11-16. legislation.govt.nz refused automated reading, so the Act itself was not read.

**Mode: `published_only`.** The regulator's description of deemed consent is the published-address rule. This is the CO-004 default, confirmed.

### United Kingdom (GB)

**Rule.** The ICO, the regulator: "The PECR rule on direct marketing by electronic mail does not apply to corporate subscribers. For example, this means you can send B2B direct marketing emails or texts to any corporate body. You do not need their consent under PECR to send such messages." However, "sole traders and other types of partnerships are classed as 'individual subscribers' and PECR treats them the same as individuals", so "you can only market them by electronic mail if they have specifically consented, or the 'soft opt-in' applies."

**Who it covers.** Companies, LLPs and Scottish partnerships: allowed without consent. Sole traders and other partnerships: consent needed. Named individuals at a company: the ICO says "the email address … of an employee at a corporate body would constitute a corporate subscriber for the purposes of PECR", so PECR allows it, but UK GDPR applies: "you must tell them about this and have a lawful basis".

**Every message must contain.** You must "not disguise or conceal your identity" and must "give a valid address for business to opt-out or unsubscribe". The ICO says you should honour a corporate subscriber's opt-out.

**Primary source.** ICO, [Business-to-business marketing](https://ico.org.uk/for-organisations/direct-marketing-and-privacy-and-electronic-communications/business-to-business-marketing/). ico.org.uk timed out, so it was read on 2026-11-16 from the Internet Archive copy taken 2026-11-14 ([snapshot](https://web.archive.org/web/20261114173526/https://ico.org.uk/for-organisations/direct-marketing-and-privacy-and-electronic-communications/business-to-business-marketing/)).

**Company legal forms** (CO-048): `Ltd`, `Limited`, `PLC`, `LLP`. Companies House, the registry: "The name of a private company limited by shares or guarantee must end with 'limited' or 'Ltd'", "The name of a public company must end with 'public limited company' or 'plc' (with or without full stops)", and "You can only use expressions and abbreviations which describe a form of company, at the end of a name." An LLP's name "must end in 'Limited Liability Partnership' or 'LLP'", and the ICO (above) counts LLPs as corporate subscribers. A sole trader's name must not "include 'limited', 'Ltd', 'limited liability partnership', 'LLP', 'public limited company' or 'plc'". A limited partnership is not on the list: outside Scotland it is one of the partnerships PECR treats as individuals. Not recognised, so skipped: the Welsh endings, `p.l.c.` written with full stops, and guarantee companies exempt from "limited". Sources, read 2026-11-17: Companies House, [Incorporation and names](https://www.gov.uk/government/publications/incorporation-and-names/incorporation-and-names) (updated 19 October 2026); GOV.UK, [Set up and run a limited liability partnership](https://www.gov.uk/set-up-and-run-limited-liability-partnership); GOV.UK, [Set up as a sole trader: choose your business name](https://www.gov.uk/set-up-sole-trader/choose-your-business-name). legislation.gov.uk (Companies Act 2006 ss. 58–59) answered with a bot challenge, so the Act itself was not read.

**Legal reading: `companies_only`.** Email to corporate bodies needs no consent under PECR, but sole traders and most partnerships are protected like individuals. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Ireland (IE)

**Rule.** S.I. No. 336 of 2011, reg 13(1), requires consent for marketing email "to a subscriber or user who is a natural person". Reg 13(2) excludes "an electronic mail to an email address that reasonably appears to the sender to be an email address used mainly by the subscriber or user in the context of their commercial or official activity and the unsolicited communication relates solely to that commercial or official activity". Reg 13(4) lets marketing email go to "a subscriber or user other than a natural person" unless it "has notified the person that the subscriber or user does not consent".

**Who it covers.** Companies and other non-natural persons: allowed, opt-out. Sole traders and partners (natural persons): allowed at an address used mainly for their business, when the message relates solely to that business. Named individuals at a company: the same business-address rule.

**Every message must contain** (reg 13(12)). The sender's identity, not disguised or concealed; "a valid address to which the recipient may send a request that such communication shall cease"; and no encouragement to visit sites that breach the e-commerce regulations.

**Primary source.** Irish Statute Book, [European Communities (Electronic Communications Networks and Services) (Privacy and Electronic Communications) Regulations 2011, S.I. No. 336 of 2011](https://www.irishstatutebook.ie/eli/2011/si/336/made/en/print), reg 13, read 2026-11-16 (as-made text).

**Mode: `on`.** Business addresses are outside the consent rule when the message is only about the recipient's business, and companies can be emailed until they object. The bot's messages about a business's own website meet that condition.

### Netherlands (NL)

**Rule.** Telecommunicatiewet art. 11.7(1) prohibits unsolicited commercial email "tenzij de verzender kan aantonen dat de desbetreffende eindgebruiker daarvoor voorafgaand toestemming heeft verleend" ("unless the sender can show that the end user concerned gave prior consent"). Art. 11.7(3)(a) waives consent for legal persons and professionals only where the sender uses "elektronische contactgegevens die door de desbetreffende eindgebruiker voor het ontvangen van ongevraagde communicatie voor commerciële, ideële of charitatieve doeleinden zijn bestemd en bekendgemaakt" ("electronic contact details that the end user has designated and published for receiving unsolicited commercial, idealistic or charitable communications").

**Who it covers.** Everyone, companies included, needs consent, unless the address was published specifically for receiving unsolicited commercial messages.

**Every message must contain.** Not relevant while `off`.

**Primary source.** wetten.overheid.nl, [Telecommunicatiewet, art. 11.7](https://wetten.overheid.nl/BWBR0009950/) (version in force from 15-08-2026), read 2026-11-16.

**Mode: `off`.** The only business exception needs an address published for receiving unsolicited commercial messages, which the bot cannot tell apart from an ordinary published contact address.

### Sweden (SE)

**Rule.** Marknadsföringslagen (2008:486) §19: "En näringsidkare får vid marknadsföring till en fysisk person använda elektronisk post … bara om den fysiska personen har samtyckt till det på förhand." ("A trader may use electronic mail when marketing to a natural person … only if the natural person has consented in advance.") §20: "Vid marknadsföring med elektronisk post ska meddelandet alltid innehålla en giltig adress till vilken mottagaren kan sända en begäran om att marknadsföringen ska upphöra. Detta gäller även vid marknadsföring till en juridisk person." ("When marketing by email the message must always contain a valid address to which the recipient can send a request that the marketing stop. This also applies when marketing to a legal person.")

**Who it covers.** Legal persons (companies): allowed without consent. Sole traders (natural persons): consent needed. Named individuals at a company: not settled by the statute. The regulator's guidance was not readable, so the bot uses only role addresses.

**Every message must contain.** A valid address for stopping the marketing (§20); the sender's identity.

**Primary source.** Riksdagen, [Marknadsföringslag (2008:486)](https://data.riksdagen.se/dokument/sfs-2008-486.html), §§19–20, read 2026-11-16.

**Company legal forms** (CO-048): `AB`. Aktiebolagslagen (2005:551) 28 kap. 1 §: "Ett aktiebolags företagsnamn ska innehålla ordet aktiebolag eller förkortningen AB." ("A limited company's name must contain the word aktiebolag or the abbreviation AB.") 28 kap. 3 § keeps AB out even of a company's secondary name ("förkortningen AB får dock inte tas in i ett särskilt företagsnamn"), and lagen (2018:1653) om företagsnamn 2 kap. 2 § refuses any name "ägnat att vilseleda allmänheten" ("liable to mislead the public"), such as a sole trader's name that claims to be a company. Not recognised, so skipped: a public company written `AB (publ)`, whose last word is "(publ)". Sources, read 2026-11-17: Riksdagen, [Aktiebolagslag (2005:551)](https://data.riksdagen.se/dokument/sfs-2005-551.html) and [Lag (2018:1653) om företagsnamn](https://data.riksdagen.se/dokument/sfs-2018-1653.html). Bolagsverket's page on sole traders' names timed out, so it was not read.

**Legal reading: `companies_only`.** Consent is required only for natural persons, and §20 expressly contemplates marketing email to legal persons. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Denmark (DK)

**Rule.** Markedsføringsloven §10(1): "En erhvervsdrivende må ikke rette henvendelse til nogen ved brug af elektronisk post … med henblik på direkte markedsføring, medmindre den pågældende har givet sit forudgående samtykke hertil." ("A trader may not contact anyone by email … for direct marketing unless that person has given prior consent.")

**Who it covers.** Everyone ("nogen", anyone), companies included.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Retsinformation, [Bekendtgørelse af lov om markedsføring, LBK nr. 1420 af 2024](https://www.retsinformation.dk/eli/lta/2024/1420), §10, read 2026-11-16.

**Mode: `off`.** Prior consent is required for all recipients.

### Norway (NO)

**Rule.** Markedsføringsloven §15: "I næringsvirksomhet er det forbudt, uten mottakerens forutgående samtykke, å rette markedsføringshenvendelser til fysiske personer ved elektroniske kommunikasjonsmetoder som tillater individuell kommunikasjon, som for eksempel elektronisk post …" ("In business it is prohibited, without the recipient's prior consent, to send marketing to natural persons by electronic methods that allow individual communication, such as email …"). The section adds that the E-commerce Act's §9 on electronic marketing also applies.

**Who it covers.** Enterprises (legal persons): not covered by the consent rule. Sole traders (natural persons): consent needed. Named individuals at a company: the statute protects "fysiske personer". The Consumer Authority's guidance on work addresses did not load, so the bot uses only role addresses.

**Every message must contain.** The sender's identity and a way to opt out (E-commerce Act §9, not read here; the bot includes both regardless).

**Primary source.** Lovdata, [Lov om kontroll med markedsføring og avtalevilkår mv. (markedsføringsloven), LOV-2009-01-09-2](https://lovdata.no/dokument/NL/lov/2009-01-09-2), §15, read 2026-11-16.

**Company legal forms** (CO-048): `AS`, `ASA`. Foretaksnavneloven § 2-2: "Foretaksnavn for aksjeselskap skal inneholde ordet aksjeselskap eller forkortelsen AS. Foretaksnavn for allmennaksjeselskap skal inneholde ordene allmennaksjeselskap eller forkortelsen ASA." A sole trader's name "skal inneholde innehaverens etternavn" (must contain the owner's surname), and "Foretaksnavn må ikke inneholde annen foretaksbetegnelse enn den som angir foretakets egen organisasjonsform. Foretaksbetegnelsen skal stå bakerst i foretaksnavnet." ("A name must not contain a form designation other than the one for the business's own form. The designation stands last in the name.") Source: Lovdata, [Lov om foretaksnavn og andre forretningskjennetegn (foretaksnavneloven), LOV-1985-06-21-79](https://lovdata.no/dokument/NL/lov/1985-06-21-79), § 2-2, read 2026-11-17.

**Legal reading: `companies_only`.** The consent rule covers natural persons only. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Finland (FI)

**Rule.** Act on Electronic Communications Services (917/2014) §200(1): direct marketing by email "saa kohdistaa vain sellaisiin luonnollisiin henkilöihin, jotka ovat antaneet siihen ennalta suostumuksensa" ("may be directed only at natural persons who have given prior consent"). §202: "Suoramarkkinointia yhteisölle saa harjoittaa, jollei tämä ole sitä nimenomaisesti kieltänyt." ("Direct marketing to a legal entity is allowed unless it has expressly refused it.")

**Who it covers.** Companies and other entities: allowed, opt-out. Sole traders (natural persons): consent needed. Named individuals at a company: not settled by the statute; the bot uses only role addresses.

**Every message must contain.** §202: an easy, free way to refuse further use of the contact details, in every message, clearly announced. §203: the message must be clearly and unambiguously recognisable as marketing when received.

**Primary source.** Finlex, [Laki sähköisen viestinnän palveluista 917/2014](https://finlex.fi/fi/laki/ajantasa/2014/20140917) (consolidated), §§200, 202, 203, read 2026-11-16.

**Company legal forms** (CO-048): `Oy`, `Oyj`. The Finnish Patent and Registration Office (PRH), which keeps the Trade Register: "A company name must contain an indication of the corporate form"; for a limited company that is "Osakeyhtiö or oy", and for a public limited company "Julkinen osakeyhtiö or oyj". For a private trader (sole trader): "Indication not mandatory. Tmi or Toiminimi are often used in practice." And "A company name shall not be liable to mislead the public." Not recognised, so skipped: the Swedish-language forms `Ab` and `Abp`, and a form written first (`Oy Example`). Source: PRH, [Company name instructions](https://www.prh.fi/en/companiesandorganisations/yritystennimet/nimiohjeet.html), updated 24.02.2026, read 2026-11-17. Finlex now renders statutes with JavaScript, so the Company Names Act itself was not read.

**Legal reading: `companies_only`.** Legal entities can be emailed until they object, and natural persons need consent. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Switzerland (CH)

**Rule.** Not read. The Federal Act against Unfair Competition (UWG/LCD) art. 3(1)(o) is understood to cover mass advertising by email without consent, but the official text could not be read.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Fedlex, [Bundesgesetz gegen den unlauteren Wettbewerb (UWG), SR 241](https://www.fedlex.admin.ch/eli/cc/1988/223_223_223/de). The attempt on 2026-11-16 failed because the page needs JavaScript.

**Mode: `off`.** No primary source could be read.

## Tier 2

### Germany (DE)

**Rule.** UWG §7(2) Nr. 2: unreasonable harassment is always assumed "bei Werbung unter Verwendung … elektronischer Post, ohne dass eine vorherige ausdrückliche Einwilligung des Adressaten vorliegt" ("for advertising by … email without the addressee's prior express consent"). §7(3) allows only the existing-customer exception.

**Who it covers.** Every addressee, businesses included.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Gesetze im Internet, [Gesetz gegen den unlauteren Wettbewerb, §7](https://www.gesetze-im-internet.de/uwg_2004/__7.html), read 2026-11-16.

**Mode: `off`.** Prior express consent is required for all recipients.

### France (FR)

**Rule.** The CNIL, the regulator, says marketing to professionals "peut être fondée sur l'intérêt légitime de l'organisme lorsque l'objet de la sollicitation est en rapport avec la profession de la personne démarchée" ("may rest on the organisation's legitimate interest when the subject is related to the profession of the person approached"). But the person must have been told their address might be used for marketing and be able to object: "il faut s'assurer que la personne concernée a été informée de la possible utilisation de son adresse électronique … pour de la prospection et est en mesure de s'y opposer." Separately: "Les adresses génériques de type info[@]nomsociete.fr, contact[@]nomsociete.fr ou commande[@]nomsociete.fr, qui concernent de personnes morales, ne sont pas soumises aux principes rappelés ci-dessus." ("Generic addresses such as info@, contact@ or commande@company.fr, which belong to legal persons, are not subject to the principles above.")

**Who it covers.** Legal persons' generic addresses: outside the consent and objection rules. Sole traders and named individuals: allowed only if related to their profession and they were told beforehand and can object, which addresses found on a website do not meet.

**Every message must contain.** "chaque sollicitation doit obligatoirement permettre à la personne concernée de prendre connaissance de l'identité de l'organisation qui l'émet ainsi que d'exprimer … par un moyen simple, son refus de recevoir de nouvelles sollicitations" ("every message must show the sender's identity and offer a simple way to refuse further messages").

**Primary source.** CNIL, [La prospection commerciale par courrier électronique](https://www.cnil.fr/fr/la-prospection-commerciale-par-courrier-electronique), read 2026-11-16.

**Company legal forms** (CO-048): `SAS`, `SASU`, `SARL`, `EURL`, `SA`. The Ministry of Justice's guide, written by Entreprendre Service Public: a company's name "doit être immédiatement précédée ou suivie de la mention de sa forme juridique" ("must be immediately preceded or followed by its legal form"), citing Code de commerce L223-1 (SARL) and L224-1 (sociétés par actions). A sole trader (EI) trades under their own name, which "doit être précédé ou suivi de la mention 'entrepreneur individuel' ou 'EI'", and "votre entreprise est alors une personne physique, en opposition à une société qui est une personne morale" ("your business is then a natural person, as opposed to a company, which is a legal person"). "L'EURL est une société à responsabilité limitée (SARL) comprenant un seul associé", and the SASU "est une société commerciale équivalente à la SAS", with "un associé unique": both are companies even with one owner. The last-word rule matters most for `SA`, because "sa" is also an everyday word. Not recognised, so skipped: a form written first (`SARL Example`) or with full stops (`S.A.`). Sources, read 2026-11-17, on justice.fr: [company names](https://www.justice.fr/fiche/choisir-proteger-denomination-societe) (updated 6 October 2023), [sole-trader names](https://www.justice.fr/fiche/choisir-proteger-denomination-votre-entreprise-individuelle-dont-micro-entreprise) (7 September 2023), [EURL](https://www.justice.fr/fiche/entreprise-unipersonnelle-responsabilite-limitee-eurl-faut-savoir) (21 February 2026), [SASU](https://www.justice.fr/fiche/societe-actions-simplifiee-unipersonnelle-sasu-faut-savoir) (6 February 2026). Légifrance (Code de commerce) answered with a bot challenge, so the code itself was not read.

**Legal reading: `companies_only`.** The regulator puts generic addresses of companies outside the consent rule, which is what the role-address check enforces. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Italy (IT)

**Rule.** Not read. Codice in materia di protezione dei dati personali art. 130 is understood to require consent for marketing email, but the official text did not load.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Normattiva, [D.Lgs. 30 giugno 2003, n. 196](https://www.normattiva.it/uri-res/N2Ls?urn:nir:stato:decreto.legislativo:2003-06-30;196). The attempt on 2026-11-16 returned only the table of contents, and the article page returned an error.

**Mode: `off`.** No primary source could be read.

### Spain (ES)

**Rule.** LSSI art. 21(1): "Queda prohibido el envío de comunicaciones publicitarias o promocionales por correo electrónico … que previamente no hubieran sido solicitadas o expresamente autorizadas por los destinatarios de las mismas." ("Sending advertising or promotional communications by email … that the recipients did not request or expressly authorise beforehand is prohibited.") Art. 21(2) allows only the existing-customer exception.

**Who it covers.** Every recipient, businesses included.

**Every message must contain.** Not relevant while `off`.

**Primary source.** BOE, [Ley 34/2002, de servicios de la sociedad de la información y de comercio electrónico](https://www.boe.es/buscar/act.php?id=BOE-A-2002-13758), art. 21, read 2026-11-16.

**Mode: `off`.** Prior request or authorisation is required for all recipients.

### Belgium (BE)

**Rule.** Not read. Secondary sources point to a Royal Decree of 4 April 2003 that allows email to legal persons at impersonal addresses (such as `info@`) without consent, but no mode is raised on a secondary source.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Justel, [Arrêté royal du 4 avril 2003 visant à réglementer l'envoi de publicités par courrier électronique](https://www.ejustice.just.fgov.be/eli/arrete/2003/04/04/2003011166/justel), and FPS Economy's spamming page. Both returned a bot challenge on 2026-11-16.

**Mode: `off`.** No primary source could be read. This is the strongest candidate for a later `companies_only` once the decree is read.

### Austria (AT)

**Rule.** Not read. TKG 2021 §174 is understood to require prior consent for marketing email to all recipients.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** RIS, [Telekommunikationsgesetz 2021, §174](https://www.ris.bka.gv.at/GeltendeFassung.wxe?Abfrage=Bundesnormen&Gesetzesnummer=20011678). It returned HTTP 503 on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Poland (PL)

**Rule.** Not read. The Electronic Communications Law of 12 July 2024 is understood to require consent for direct marketing by email to all end users.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** ISAP, [Ustawa z dnia 12 lipca 2024 r. Prawo komunikacji elektronicznej](https://isap.sejm.gov.pl/isap.nsf/DocDetails.xsp?id=WDU20240001221). It went into a redirect loop on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Portugal (PT)

**Rule.** Not read. Secondary sources say Lei 41/2004 art. 13.º-A requires consent for natural persons, while art. 13.º-B lets legal persons be emailed unless they appear on a national objection list that senders must consult.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Diário da República, [Lei n.º 41/2004 (consolidated)](https://diariodarepublica.pt/dr/legislacao-consolidada/lei/2004-34489775). The page needs JavaScript, and the attempt on 2026-11-16 failed.

**Mode: `off`.** No primary source could be read. Even if the secondary account is right, the bot cannot check the national objection list.

### Luxembourg (LU)

**Rule.** Not read. The law of 30 May 2005 on privacy in electronic communications, art. 11, governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Legilux, [Loi du 30 mai 2005](https://legilux.public.lu/eli/etat/leg/loi/2005/05/30/n2/jo). The page needs JavaScript, and the attempt on 2026-11-16 failed.

**Mode: `off`.** No primary source could be read.

## Tier 3

### Czechia (CZ)

**Rule.** Act No. 480/2004 Coll. §7(2): "Podrobnosti elektronického kontaktu lze za účelem šíření obchodních sdělení elektronickými prostředky využít pouze ve vztahu k uživatelům, kteří k tomu dali předchozí souhlas." ("Electronic contact details may be used to send commercial communications only to users who have given prior consent.")

**Who it covers.** All users, businesses included.

**Every message must contain.** Not relevant while `off`.

**Primary source.** [Zákon č. 480/2004 Sb., o některých službách informační společnosti, §7](https://www.zakonyprolidi.cz/cs/2004-480), consolidated text read 2026-11-16. This site republishes the official text; the official e-Sbírka portal needs JavaScript.

**Mode: `off`.** Prior consent is required for all users.

### Romania (RO)

**Rule.** Not read. Law 506/2004 art. 12 governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Portal legislativ, [Legea nr. 506/2004](https://legislatie.just.ro/Public/DetaliiDocument/56973). The connection was reset on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Greece (GR)

**Rule.** Not read. Law 3471/2006 art. 11 governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Hellenic DPA, [Νόμος 3471/2006](https://www.dpa.gr/el/enimerwtiko/nomothesia/nomos-3471-2006). It returned HTTP 403 on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Hungary (HU)

**Rule.** Act XLVIII of 2008 (Grt.) §6(1): advertising "természetes személynek … elektronikus levelezés … útján … kizárólag akkor közölhető, ha ahhoz a reklám címzettje előzetesen egyértelműen és kifejezetten hozzájárult" ("may be sent to a natural person by email … only if the addressee has given clear and express prior consent"). Neither this nor Act CVIII of 2001 §14 says plainly what applies to legal persons.

**Who it covers.** Natural persons, including sole traders: consent needed. Companies: unclear from the texts read.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Nemzeti Jogszabálytár / Jogtár, [2008. évi XLVIII. törvény, 6. §](https://net.jogtar.hu/jogszabaly?docid=a0800048.tv) and [2001. évi CVIII. törvény, 14. §](https://net.jogtar.hu/jogszabaly?docid=a0100108.tv), read 2026-11-16.

**Mode: `off`.** The rule for companies is unclear.

### Slovakia (SK)

**Rule.** Not read. Act No. 452/2021 Coll. on electronic communications governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Slov-Lex, [Zákon č. 452/2021 Z. z.](https://www.slov-lex.sk/pravne-predpisy/SK/ZZ/2021/452/). The page needs JavaScript, and the attempt on 2026-11-16 failed.

**Mode: `off`.** No primary source could be read.

### Bulgaria (BG)

**Rule.** Not read. The Electronic Commerce Act art. 6 governs unsolicited commercial communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** [Закон за електронната търговия](https://www.lex.bg/laws/ldoc/2135530547). It returned HTTP 403 on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Croatia (HR)

**Rule.** Zakon o elektroničkim komunikacijama art. 50(1): use of email "u svrhu izravne promidžbe i prodaje dopuštena je samo uz prethodno pribavljenu privolu krajnjeg korisnika" ("for direct marketing and sales is allowed only with the end user's prior consent"). Art. 50(4): "Odredbe stavaka 1. i 2. ovoga članka ne primjenjuju se na komunikaciju iz stavka 1. ovoga članka prema pravnim osobama u svrhu izravne promidžbe i prodaje." ("Paragraphs 1 and 2 do not apply to such communications to legal persons for direct marketing and sales.")

**Who it covers.** Legal persons: allowed without consent. Sole traders (obrtnici, natural persons): consent needed. Named individuals at a company: not settled by the statute; the bot uses only role addresses.

**Every message must contain** (art. 50(3)). The sender's identity, not misrepresented or concealed; a valid email address or number where the recipient can ask, free of charge, for the messages to stop.

**Primary source.** Narodne novine, [Zakon o elektroničkim komunikacijama, NN 76/2022](https://narodne-novine.nn.hr/clanci/sluzbeni/2022_07_76_1116.html), art. 50, read 2026-11-16. The consolidated text on zakon.hr, which includes later amendments, has the same art. 50(4).

**Company legal forms** (CO-048): `d.o.o.`, `j.d.o.o.`, `d.d.`. Zakon o trgovačkim društvima čl. 4: "Trgovačko društvo svojstvo pravne osobe stječe upisom u sudski registar." ("A company becomes a legal person on entry in the court register.") Čl. 13(2): "tvrtka dioničkoga društva mora sadržavati riječi »dioničko društvo« ili oznaku »d.d.«; 4. tvrtka društva s ograničenom odgovornošću mora sadržavati riječi »društvo s ograničenom odgovornošću« ili oznaku »d.o.o.«", to which NN 111/2012 added the simple limited company's "oznaku »j.d.o.o.«". A sole trader (obrt) is a natural person, not a trgovačko društvo. Not recognised, so skipped: a form written first or with spaces (`d. o. o.`). Sources, read 2026-11-17: Narodne novine, [Zakon o trgovačkim društvima, pročišćeni tekst, NN 152/2011](https://narodne-novine.nn.hr/clanci/sluzbeni/2011_12_152_3144.html), čl. 4 and 13, and [NN 111/2012](https://narodne-novine.nn.hr/clanci/sluzbeni/2012_10_111_2392.html), čl. 1. The consolidated text on zakon.hr, which includes later amendments, has the same čl. 4 and čl. 13(2).

**Legal reading: `companies_only`.** The consent rule expressly does not apply to legal persons. **Seeded mode: `off`.** The guard can now tell a company from a sole trader by its legal form (above). Switching this country to `companies_only` is the owner's decision, in **Settings → Countries**, after reading this section.

### Slovenia (SI)

**Rule.** Not read. ZEKom-2 governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** PISRS, [Zakon o elektronskih komunikacijah (ZEKom-2)](https://pisrs.si/pregledPredpisa?id=ZAKO8611). The page needs JavaScript, and the attempt on 2026-11-16 failed.

**Mode: `off`.** No primary source could be read.

### Lithuania (LT)

**Rule.** Not read. The Law on Electronic Communications governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** e-Seimas, [Elektroninių ryšių įstatymas](https://e-seimas.lrs.lt/portal/legalAct/lt/TAD/TAIS.389594/asr). It returned HTTP 403 on 2026-11-16.

**Mode: `off`.** No primary source could be read.

### Latvia (LV)

**Rule.** The Consumer Rights Protection Centre (PTAC), a regulator, states that commercial communications may not be sent by email "if the recipient of the service has not previously given free and unambiguous consent".

**Who it covers.** Every recipient of the service.

**Every message must contain.** Not relevant while `off`.

**Primary source.** PTAC, [Commercial communication](https://ptac.gov.lv/en/commercial-communication), read 2026-11-16.

**Mode: `off`.** Prior consent is required.

### Estonia (EE)

**Rule.** The Electronic Communications Act §103¹ (English translation, version in force 01.01.2019–14.03.2019) requires prior consent for natural persons. It allows use of a legal person's contact details if "a clear and distinct opportunity is given to refuse such use of contact details free of charge and in an easy manner". The current consolidated text could not be read.

**Who it covers.** On the 2019 text: legal persons opt-out, natural persons consent.

**Every message must contain.** On the 2019 text: the sender must be identifiable, and the message must say how to refuse.

**Primary source.** Riigi Teataja, [Electronic Communications Act (English translation, 2019 version)](https://www.riigiteataja.ee/en/eli/524012019006/consolide), read 2026-11-16. The current version's page needs JavaScript.

**Mode: `off`.** The only text read is seven years old. Once the current §103¹ is confirmed unchanged, Estonia is a candidate for `companies_only`.

### Cyprus (CY)

**Rule.** Law 112(I)/2004 art. 106(1): email for direct marketing "επιτρέπεται μόνο στην περίπτωση συνδρομητών ή χρηστών, οι οποίοι έχουν δώσει εκ των προτέρων τη συγκατάθεσή τους" ("is allowed only for subscribers or users who have given prior consent"). Art. 106(5) limits (1) to natural persons and refers legal persons to a 2005 Decree on unsolicited communications to legal persons, which was not read.

**Who it covers.** Natural persons: consent needed. Legal persons: governed by the 2005 Decree (not read).

**Every message must contain.** Art. 106(4): the sender's identity, not concealed, and a valid address for stopping the messages.

**Primary source.** CyLaw, [Ο περί Ρυθμίσεως Ηλεκτρονικών Επικοινωνιών και Ταχυδρομικών Υπηρεσιών Νόμος 112(I)/2004](https://www.cylaw.org/nomoi/enop/non-ind/2004_1_112/full.html), art. 106, read 2026-11-16.

**Mode: `off`.** The rule for legal persons sits in a decree that was not read.

### Malta (MT)

**Rule.** S.L. 586.01 reg 9(1) prohibits marketing email "to a subscriber or user, irrespective of whether such subscriber or user is a natural person or legal person, unless the subscriber or user has given his prior consent in writing".

**Who it covers.** Everyone, companies included.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Legislation Malta, [Processing of Personal Data (Electronic Communications Sector) Regulations, S.L. 586.01](https://legislation.mt/eli/sl/586.1/eng/pdf), reg 9, read 2026-11-16.

**Mode: `off`.** Prior written consent is required from natural and legal persons alike.

### Iceland (IS)

**Rule.** Not read. The Electronic Communications Act No. 70/2022 governs unsolicited communications.

**Who it covers.** Unknown from a primary source.

**Every message must contain.** Not relevant while `off`.

**Primary source.** Althingi, [Lög um fjarskipti nr. 70/2022](https://www.althingi.is/lagas/nuna/2022070.html). It returned HTTP 403 on 2026-11-16.

**Mode: `off`.** No primary source could be read.

## Summary

The mode is the seeded mode; where the legal reading allows more, it follows in brackets.

| Country | Code | Mode | Source |
|---|---|---|---|
| United States | US | `on` | [FTC CAN-SPAM guide](https://www.ftc.gov/business-guidance/resources/can-spam-act-compliance-guide-business) |
| Canada | CA | `published_only` | [CASL ss. 6, 10(9)](https://laws-lois.justice.gc.ca/eng/acts/E-1.6/) |
| Australia | AU | `published_only` | [Spam Act 2003 Sch 2 cl 4](https://www.legislation.gov.au/C2004A01214/latest/text) |
| New Zealand | NZ | `published_only` | [DIA spam FAQ](https://www.dia.govt.nz/Spam-Frequently-Asked-Questions) |
| United Kingdom | GB | `off` (legal reading: `companies_only`) | [ICO B2B marketing](https://ico.org.uk/for-organisations/direct-marketing-and-privacy-and-electronic-communications/business-to-business-marketing/) |
| Ireland | IE | `on` | [S.I. 336/2011 reg 13](https://www.irishstatutebook.ie/eli/2011/si/336/made/en/print) |
| Netherlands | NL | `off` | [Telecommunicatiewet art. 11.7](https://wetten.overheid.nl/BWBR0009950/) |
| Sweden | SE | `off` (legal reading: `companies_only`) | [Marknadsföringslag §§19–20](https://data.riksdagen.se/dokument/sfs-2008-486.html) |
| Denmark | DK | `off` | [Markedsføringsloven §10](https://www.retsinformation.dk/eli/lta/2024/1420) |
| Norway | NO | `off` (legal reading: `companies_only`) | [Markedsføringsloven §15](https://lovdata.no/dokument/NL/lov/2009-01-09-2) |
| Finland | FI | `off` (legal reading: `companies_only`) | [Act 917/2014 §§200, 202](https://finlex.fi/fi/laki/ajantasa/2014/20140917) |
| Switzerland | CH | `off` | Not read |
| Germany | DE | `off` | [UWG §7](https://www.gesetze-im-internet.de/uwg_2004/__7.html) |
| France | FR | `off` (legal reading: `companies_only`) | [CNIL, prospection par courrier électronique](https://www.cnil.fr/fr/la-prospection-commerciale-par-courrier-electronique) |
| Italy | IT | `off` | Not read |
| Spain | ES | `off` | [LSSI art. 21](https://www.boe.es/buscar/act.php?id=BOE-A-2002-13758) |
| Belgium | BE | `off` | Not read |
| Austria | AT | `off` | Not read |
| Poland | PL | `off` | Not read |
| Portugal | PT | `off` | Not read |
| Luxembourg | LU | `off` | Not read |
| Czechia | CZ | `off` | [Act 480/2004 §7](https://www.zakonyprolidi.cz/cs/2004-480) |
| Romania | RO | `off` | Not read |
| Greece | GR | `off` | Not read |
| Hungary | HU | `off` | [Grt. §6](https://net.jogtar.hu/jogszabaly?docid=a0800048.tv) |
| Slovakia | SK | `off` | Not read |
| Bulgaria | BG | `off` | Not read |
| Croatia | HR | `off` (legal reading: `companies_only`) | [ZEK art. 50, NN 76/2022](https://narodne-novine.nn.hr/clanci/sluzbeni/2022_07_76_1116.html) |
| Slovenia | SI | `off` | Not read |
| Lithuania | LT | `off` | Not read |
| Latvia | LV | `off` | [PTAC, commercial communication](https://ptac.gov.lv/en/commercial-communication) |
| Estonia | EE | `off` | [ECA §103¹ (2019 translation)](https://www.riigiteataja.ee/en/eli/524012019006/consolide) |
| Cyprus | CY | `off` | [Law 112(I)/2004 art. 106](https://www.cylaw.org/nomoi/enop/non-ind/2004_1_112/full.html) |
| Malta | MT | `off` | [S.L. 586.01 reg 9](https://legislation.mt/eli/sl/586.1/eng/pdf) |
| Iceland | IS | `off` | Not read |
