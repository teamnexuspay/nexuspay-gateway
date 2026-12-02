#!/usr/bin/env python3
"""Compile the Nexus XSDs (contracts/xsd) into the compact JSON schemas that the Go validator in
nexus/xsd embeds. Run after an XSD changes:  python3 tools/xsd2json.py
Only the XSD features the Nexus schemas use are supported (named types, sequence, choice,
simpleContent with a required attribute, facets); anything else stops the script."""
import glob, json, os, sys
import xml.etree.ElementTree as ET

XS = "{http://www.w3.org/2001/XMLSchema}"
HERE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SRC = os.path.join(HERE, "contracts", "xsd")
OUT = os.path.join(HERE, "nexus", "xsd", "schemas")
BUILTIN = {"xs:string": "string", "xs:decimal": "decimal", "xs:date": "date", "xs:dateTime": "dateTime",
           "xs:boolean": "boolean", "xs:gYear": "gYear"}
FACETS = {"minLength", "maxLength", "length", "totalDigits", "fractionDigits", "minInclusive"}


def fail(msg):
    sys.exit(f"xsd2json: {msg}")


def occurs(e):
    mx = e.get("maxOccurs", "1")
    return int(e.get("minOccurs", "1")), (-1 if mx == "unbounded" else int(mx))


def particle(p):
    tag = p.tag.replace(XS, "")
    if tag == "element":
        mn, mx = occurs(p)
        return {"e": p.get("name"), "t": p.get("type"), "min": mn, "max": mx}
    if tag == "choice":
        mn, mx = occurs(p)
        if mx != 1:
            fail("repeating choice")
        return {"choice": [particle(c) for c in p if c.tag == XS + "element"], "min": mn}
    fail(f"unsupported particle {tag}")


def compile_schema(path):
    root = ET.parse(path).getroot()
    if root.get("elementFormDefault") != "qualified":
        fail(f"{path}: elementFormDefault must be qualified")
    simple, complex_, top = {}, {}, None
    for n in root:
        tag = n.tag.replace(XS, "")
        if tag == "element":
            top = {"name": n.get("name"), "type": n.get("type")}
        elif tag == "simpleType":
            r = n.find(XS + "restriction")
            if r is None:
                fail(f"simpleType {n.get('name')} without restriction")
            s = {"base": r.get("base")}
            for f in r:
                ft = f.tag.replace(XS, "")
                if ft == "enumeration":
                    s.setdefault("enum", []).append(f.get("value"))
                elif ft == "pattern":
                    s.setdefault("pattern", []).append(f.get("value"))
                elif ft in FACETS:
                    s[ft] = f.get("value")
                elif ft != "annotation":
                    fail(f"facet {ft}")
            simple[n.get("name")] = s
        elif tag == "complexType":
            kids = [k for k in n if k.tag != XS + "annotation"]
            if len(kids) != 1:
                fail(f"complexType {n.get('name')}")
            k = kids[0]
            kt = k.tag.replace(XS, "")
            if kt == "sequence":
                complex_[n.get("name")] = {"seq": [particle(p) for p in k]}
            elif kt == "choice":
                complex_[n.get("name")] = {"seq": [particle(k)]}
            elif kt == "simpleContent":
                ext = k.find(XS + "extension")
                attrs = [{"name": a.get("name"), "t": a.get("type"), "required": a.get("use") == "required"}
                         for a in ext.findall(XS + "attribute")]
                complex_[n.get("name")] = {"text": ext.get("base"), "attrs": attrs}
            else:
                fail(f"complexType content {kt}")
    # Flatten simple types: each resolves to a builtin base with all facets of its derivation chain.
    flat = {}

    def resolve(name):
        if name in flat:
            return flat[name]
        s = simple[name]
        if s["base"] in BUILTIN:
            out = {"base": BUILTIN[s["base"]], "patterns": []}
        else:
            parent = resolve(s["base"])
            out = {k: (list(v) if isinstance(v, list) else v) for k, v in parent.items()}
        if "pattern" in s:
            out["patterns"].append(s["pattern"])        # XSD: patterns of one step are ORed, steps are ANDed
        if "enum" in s:
            out["enum"] = s["enum"]
        for f in FACETS:
            if f in s:
                out[f] = s[f]
        flat[name] = out
        return out

    for name in simple:
        resolve(name)
    for t in complex_.values():
        if "text" in t and t["text"] not in flat:
            fail(f"simpleContent base {t['text']}")
    return {"ns": root.get("targetNamespace"), "root": top, "simple": flat, "complex": complex_}


def main():
    os.makedirs(OUT, exist_ok=True)
    files = sorted(glob.glob(os.path.join(SRC, "*_Nexus_*.xsd")))
    for f in files:
        name = os.path.basename(f).replace(".xsd", ".json")
        with open(os.path.join(OUT, name), "w") as o:
            json.dump(compile_schema(f), o, separators=(",", ":"), sort_keys=True)
    print(f"compiled {len(files)} schemas into {os.path.relpath(OUT, HERE)}")


if __name__ == "__main__":
    main()
