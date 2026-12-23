#!/usr/bin/env python3
"""Holds the generated binding to vk.xml, sharing no code with vkgen:

    go run ./internal/check . arm64 > dump.json
    python3 internal/check/check.py internal/cmd/vkgen/vk.xml dump.json procs.go

Every struct, union, constant and command the registry selects, in order, type,
offset and size, and of each wrapper the call it makes. It prints what differs
and fails if anything does."""
import sys, json, re, xml.etree.ElementTree as ET, collections
xmlp, dumpp, procsp = sys.argv[1:4]
root = ET.parse(xmlp).getroot()
D = json.load(open(dumpp)); GT, GC, GF = D['types'], D['consts'], D['funcs']
API = 'vulkan'
bad = collections.defaultdict(list)
def err(k, m): bad[k].append(m)
def api_ok(e): a = e.get('api'); return a is None or API in a.split(',')

# --- declarations: "text <type>T</type> text <name>n</name> text" ---
def decl(e):
    pre, post, name, seen = e.text or '', '', None, False
    tname = None
    for c in e:
        if c.tag == 'name': name, seen = c.text, True
        elif c.tag == 'comment': pass
        else:
            if c.tag == 'type' and not seen: tname = c.text
            if seen: post += c.text or ''
            else: pre += c.text or ''
        if seen: post += c.tail or ''
        else: pre += c.tail or ''
    return tname, pre.count('*'), name, post.strip()

types = {}
for t in root.find('types'):
    if t.tag != 'type' or not api_ok(t): continue
    n = t.get('name') or (t.find('name').text if t.find('name') is not None else None)
    if n is None and t.find('proto/name') is not None: n = t.find('proto/name').text
    if n is None: continue
    if n in types and types[n].get('category') and not t.get('category'): continue
    types[n] = t
def resolve(n):
    while n in types and types[n].get('alias'): n = types[n].get('alias')
    return n

# --- enums ---
apiconst, enumblk = {}, {}
for b in root.findall('enums'):
    enumblk[b.get('name')] = b
width = {n: int(b.get('bitwidth') or 32) for n, b in enumblk.items()}

# --- what the API selects ---
req_types, req_cmds, extdef = {}, {}, []   # extdef: (group, name, element, extnum, origin)
sel_ext, skipped_ext = [], []
blocks = []
for f in root.findall('feature'):
    if API in f.get('api').split(','): blocks.append((f, 'Vulkan ' + f.get('number'), 0))
for x in root.find('extensions'):
    if x.tag != 'extension': continue
    if API not in (x.get('supported') or '').split(','): continue
    if x.get('platform') in ('ggp', 'sci'): skipped_ext.append(x); continue
    sel_ext.append(x); blocks.append((x, x.get('name'), int(x.get('number'))))
bare = []
for blk, origin, num in blocks:
    for rq in blk.findall('require'):
        if not api_ok(rq): continue
        for c in rq:
            if c.tag == 'type': req_types.setdefault(c.get('name'), origin)
            elif c.tag == 'command': req_cmds.setdefault(c.get('name'), origin)
            elif c.tag == 'enum' and api_ok(c):
                if any(c.get(k) is not None for k in ('value', 'bitpos', 'offset', 'alias')): extdef.append((c, num, origin))
                else: bare.append((c.get('name'), origin))

cmds = {}
for c in root.find('commands'):
    if c.tag != 'command' or not api_ok(c): continue
    if c.get('alias'): cmds.setdefault(c.get('name'), c)
    else: cmds[c.find('proto/name').text] = c
def cmd_of(n):
    c = cmds.get(n)
    while c is not None and c.get('alias'): c = cmds.get(c.get('alias'))
    return c

# --- C layout, LP64, the platform types by what the platforms' own headers say ---
SC = dict(char=(1,1,'byte'), int=(4,4,'int32'), int8_t=(1,1,'int8'), uint8_t=(1,1,'uint8'), int16_t=(2,2,'int16'), uint16_t=(2,2,'uint16'),
  int32_t=(4,4,'int32'), uint32_t=(4,4,'uint32'), int64_t=(8,8,'int64'), uint64_t=(8,8,'uint64'), size_t=(8,8,'uint'), float=(4,4,'float32'), double=(8,8,'float64'))
PL = dict(Window=(8,8,'uint64'), VisualID=(8,8,'uint64'), RROutput=(8,8,'uint64'), xcb_window_t=(4,4,'uint32'), xcb_visualid_t=(4,4,'uint32'),
  DWORD=(4,4,'uint32'), HANDLE=(8,8,'uintptr'), HINSTANCE=(8,8,'uintptr'), HMONITOR=(8,8,'uintptr'), HWND=(8,8,'uintptr'), LPCWSTR=(8,8,'*uint16'), zx_handle_t=(4,4,'uint32'))
def T(n): return n[2:] if n.startswith('Vk') else ('PFN' + n[6:] if n.startswith('PFN_vk') else n)
memo = {}
def base(n):
    """size, align, Go name of a type held by value; None when it is opaque"""
    if n in SC: return SC[n]
    if n in PL: return PL[n]
    n0, n = n, resolve(n)
    if n in memo: return memo[n]
    t = types.get(n)
    r = None
    if t is not None:
        cat = t.get('category')
        if cat == 'handle': r = (8, 8, T(n))
        elif cat == 'enum': r = (8, 8, T(n)) if width.get(n, 32) == 64 else (4, 4, T(n))
        elif cat == 'bitmask':
            tt = t.find('type').text; r = (8, 8, T(n)) if tt == 'VkFlags64' else (4, 4, T(n))
            assert tt in ('VkFlags', 'VkFlags64'), (n, tt)
        elif cat == 'funcpointer': r = (8, 8, 'uintptr')
        elif cat == 'basetype':
            s = ''.join(t.itertext())
            if '__OBJC__' in s: s = s.split('#else')[1]
            tt = t.find('type')
            if '*' in s: r = (8, 8, T(n))
            elif tt is not None and tt.text in SC: r = SC[tt.text][:2] + (T(n),)
        elif cat in ('struct', 'union'): r = layout(n)[:2] + (T(n),)
    if r is None and re.match(r'StdVideo\w+(Idc|Profile|Level)$', n): r = (4, 4, n)
    memo[n] = r
    return r
def pointee(n):
    r = resolve(n)
    if types.get(r) is not None and types[r].get('category') in ('struct', 'union'): return (0, 0, T(r))
    return base(n)
def dims(post):
    out = []
    for m in re.findall(r'\[([^\]]*)\]', post):
        m = m.strip()
        out.append(int(m) if m.isdigit() else int(CONST[m]))
    return out
lay = {}
def layout(n):
    if n in lay: return lay[n]
    t = types[n]; union = t.get('category') == 'union'
    off = 0; al = 1; size = 0; ms = []; bit = None  # bit = (unit offset, unit bits, used)
    for m in t.findall('member'):
        if not api_ok(m): continue
        tn, stars, name, post = decl(m)
        bf = re.search(r':\s*(\d+)', post)
        arr = dims(post)
        if stars:
            b = pointee(tn); g = '*' * stars + b[2] if b and tn != 'void' else '*' * (stars - 1) + 'unsafe.Pointer'
            if tn != 'void' and b and types.get(resolve(tn)) is not None and types[resolve(tn)].get('category') == 'funcpointer': g = '*' * stars + 'uintptr'
            s, a = 8, 8
        else:
            b = base(tn)
            if b is None: raise SystemExit(f'{n}.{name}: {tn} by value')
            s, a, g = b
        for d in reversed(arr): s, g = s * d, f'[{d}]{g}'
        if bf:
            w = int(bf.group(1)); ub = s * 8
            if bit and bit[1] == ub and bit[2] + w <= ub: pass
            else:
                off = (off + a - 1) // a * a; bit = [off, ub, 0]; off += s
            ms.append(dict(name=name, off=bit[0], shift=bit[2], width=w, type=g, bits=True)); bit[2] += w; al = max(al, a); continue
        bit = None
        if union: ms.append(dict(name=name, off=0, size=s, type=g)); size = max(size, s)
        else:
            off = (off + a - 1) // a * a; ms.append(dict(name=name, off=off, size=s, type=g)); off += s
        al = max(al, a)
    size = size if union else off
    size = (size + al - 1) // al * al
    lay[n] = (size, al, ms, union)
    return lay[n]

# --- constants: evaluated here, on their own ---
def cval(s):
    s = s.strip()
    if s.startswith('"'): return s[1:-1]
    m = re.fullmatch(r'\(~(\d+)(U|ULL)(?:-(\d+))?\)', s)
    if m: return (~int(m[1]) & (2**64 - 1 if m[2] == 'ULL' else 2**32 - 1)) - int(m[3] or 0)
    if re.fullmatch(r'[\d.]+[fF]', s): return float(s[:-1])
    s = re.sub(r'(?i)(ull|ul|u)$', '', s) if not s.lower().startswith('0x') else re.sub(r'(?i)(ull|ul|u|l)$', '', s)
    return int(s, 0)
def evalue(e, num):
    if e.get('value') is not None: return cval(e.get('value'))
    if e.get('bitpos') is not None: return 1 << int(e.get('bitpos'))
    if e.get('offset') is not None:
        v = 1000000000 + (int(e.get('extnumber') or num) - 1) * 1000 + int(e.get('offset'))
        return -v if e.get('dir') == '-' else v
CONST, CTYPE, ALIASC = {}, {}, {}
def addc(name, v, typ, origin):
    if name in CONST and CONST[name] != v: err('registry', f'{name} two values {CONST[name]} {v}')
    CONST[name] = v; CTYPE[name] = typ
for n, b in enumblk.items():
    for e in b.findall('enum'):
        if not api_ok(e): continue
        if e.get('alias'): ALIASC[e.get('name')] = (e.get('alias'), None if b.get('type') == 'constants' else n)
        else: addc(e.get('name'), evalue(e, 0), None if n == 'API Constants' or b.get('type') == 'constants' else n, 'enums')
for e, num, origin in extdef:
    if e.get('alias'): ALIASC[e.get('name')] = (e.get('alias'), e.get('extends'))
    else: addc(e.get('name'), evalue(e, num), e.get('extends'), origin)
for n, (a, typ) in ALIASC.items():
    s = {n}
    while a in ALIASC and a not in s: s.add(a); a = ALIASC[a][0]
    if a not in CONST: err('registry', f'alias {n} -> {a} undefined'); continue
    CONST[n] = CONST[a]; CTYPE[n] = CTYPE[a]

# --- closure of needed types ---
need = set(); q = list(req_types)
for n in req_cmds:
    c = cmd_of(n)
    if c is None: err('cmd-missing-in-registry', n); continue
    for p in [c.find('proto')] + [p for p in c.findall('param') if api_ok(p)]: q.append(decl(p)[0])
while q:
    n = q.pop()
    if n is None or n in need: continue
    need.add(n); t = types.get(n)
    if t is None: continue
    if t.get('alias'): q.append(t.get('alias'))
    for a in ('requires', 'bitvalues'):
        if t.get('category') == 'bitmask' and t.get(a): q.append(t.get(a))
    for m in t.findall('member'):
        if api_ok(m): q.append(decl(m)[0])

def cap(s): return s[0].upper() + s[1:]
seen_go = set()
stat = collections.Counter()
flags_of = collections.defaultdict(list)
for n, t in types.items():
    if t.get('category') == 'bitmask' and not t.get('alias'):
        for a in ('requires', 'bitvalues'):
            if t.get(a): flags_of[t.get(a)].append(n)
macros = []
for n in sorted(need):
    t = types.get(n)
    if t is None: err('no-registry-type', n); continue
    cat = t.get('category'); g = T(n)
    if cat in ('define',): macros.append(n); continue
    if cat in (None, 'include'): continue
    if cat == 'basetype' and base(n) is None: stat['opaque basetype'] += 1; continue
    if g not in GT: err('type-missing', f'{n} ({cat}, from {req_types.get(n)})'); continue
    seen_go.add(g); go = GT[g]
    if t.get('alias'):
        stat['alias'] += 1
        want = T(resolve(n))
        if go['Kind'] != 'alias': err('alias', f'{n} is not an alias in Go')
        elif go['Alias'] != want and T(flags_of.get(resolve(n), ['?'])[0]) != go['Alias']: err('alias', f'{n}: Go {go["Alias"]} want {want}')
        continue
    if cat in ('struct', 'union'):
        size, al, ms, union = layout(n); stat[cat] += 1
        if (go['Size'], go['Align']) != (size, al): err('layout', f'{n}: Go {go["Size"]}/{go["Align"]} C {size}/{al}')
        if union:
            for m in ms:
                sig = go['Methods'].get(cap(m['name'])); stat['union member'] += 1
                if sig != f"() *{m['type']}": err('union', f'{n}.{m["name"]}: Go {sig} want () *{m["type"]}')
            if len(go['Methods']) != len(ms): err('union', f'{n}: {len(go["Methods"])} accessors {len(ms)} members')
            continue
        gf = {f['Name']: f for f in go['Fields']}
        order = [f['Name'] for f in go['Fields'] if not f['Name'].startswith('bits')]
        if order != [cap(m['name']) for m in ms if not m.get('bits')]: err('order', n)
        for m in ms:
            stat['member'] += 1
            if m.get('bits'):
                want = f"() {m['type']}"
                if go['Methods'].get(cap(m['name'])) != want: err('bitfield', f'{n}.{m["name"]}')
                stat['bitfield'] += 1; continue
            f = gf.get(cap(m['name']))
            if f is None: err('member-missing', f'{n}.{m["name"]}'); continue
            if (f['Off'], f['Size']) != (m['off'], m['size']): err('member-layout', f'{n}.{m["name"]}: Go {f["Off"]}+{f["Size"]} C {m["off"]}+{m["size"]}')
            if f['Type'] != m['type']:
                # a FlagBits alias prints as the Flags type
                mt = m['type']; bn = mt.lstrip('*[]0123456789')
                fb = GT.get(bn)
                if fb and fb['Kind'] == 'alias' and f['Type'] == mt[:len(mt)-len(bn)] + fb['Alias']: continue
                err('member-type', f'{n}.{m["name"]}: Go {f["Type"]} want {m["type"]}')
    elif cat in ('handle', 'enum', 'bitmask', 'funcpointer', 'basetype'):
        stat[cat] += 1
        want = {'handle': 'uintptr', 'funcpointer': 'uintptr'}.get(cat)
        if cat == 'enum':
            if go['Kind'] == 'alias':
                own = flags_of[n]
                if own != ['Vk' + go['Alias']]: err('flagalias', f'{n}: alias of {go["Alias"]}, owners {own}')
                if GT[go['Alias']]['Size'] != width.get(n, 32) // 8: err('flagalias', f'{n}: width {width.get(n)} alias of {go["Alias"]}')
                stat['flagbits aliased'] += 1; continue
            want = 'uint64' if width.get(n, 32) == 64 else 'int32'
            if 'FlagBits' in n: err('note-flagbits-not-alias', f'{n}: {go["Under"]}, owners {flags_of[n]}')
        if cat == 'bitmask': want = 'uint64' if t.find('type').text == 'VkFlags64' else 'uint32'
        if cat == 'basetype': want = base(n) and ({'VkRemoteAddressNV': 'unsafe.Pointer'}.get(n) or None)
        if want and go['Under'] != want: err('scalar', f'{n}: Go {go["Under"]} want {want}')
for g in GT:
    if g not in seen_go and not g.startswith('StdVideo'): err('extra-type', g + ' ' + GT[g]['Kind'])

# --- constants ---
def TC(n):
    s = n[3:] if n.startswith('VK_') else n
    return 'VK_' + s if s[0].isdigit() else s
reach = lambda typ: typ is None or typ in need
seen_c = set()
for n, v in CONST.items():
    typ = CTYPE[n]
    g = TC(n)
    # enum blocks of disabled/SC-only extensions are not the API's
    if g not in GC:
        if reach(typ): err('const-missing', f'{n} ({typ}) = {v}')
        else: stat['const of unreached type'] += 1
        continue
    seen_c.add(g); stat['const'] += 1
    gv = GC[g]['Val']; gt = GC[g]['Type']
    if isinstance(v, str): ok = gv == v
    elif isinstance(v, float): ok = eval(gv.replace('/', '/')) == v
    else: ok = '/' not in gv and '.' not in gv and int(gv) == v
    if not ok: err('const-value', f'{n}: Go {gv} registry {v}')
    if typ:
        want = T(typ); 
        if GT[want]['Kind'] == 'alias': want = GT[want]['Alias']
        if gt in GT and GT[gt]['Kind'] == 'alias': gt = GT[gt]['Alias']
        if gt != want: err('const-type', f'{n}: Go {gt} want {want}')
OWN = {'API', 'CommandCount', 'HeaderVersion', 'StructCount', 'Version', 'levelGlobal', 'levelInstance', 'levelDevice', 'shared'}
for g in GC:
    if g not in seen_c and g not in OWN: err('extra-const', f'{g} {GC[g]}')
for n, origin in bare:
    if TC(n) not in GC: err('bare-const-missing', f'{n} from {origin}')

# --- commands ---
procs = dict((m[0], m[1:]) for m in re.findall(r'\{"(vk\w+)", &(\w+), (level\w+), ([\d.e+-]+)\}', open(procsp).read()))
KIND = dict(Int=0, Int32=1, Int16=2, Int8=3, Float32=4, Float64=5, Result32=1 << 60)
def goparam(p):
    tn, stars, name, post = decl(p)
    arr = dims(post) if '[' in post else []
    if arr: stars_arr = arr[1:]
    b = base(tn)
    if stars:
        g = '*' * (stars - 1) + 'unsafe.Pointer' if (tn == 'void' or b is None) else '*' * stars + b[2]
        s = 8
    elif arr:
        g = '*' + ''.join(f'[{d}]' for d in arr[1:]) + b[2]; s = 8; return name, g, s
    elif tn == 'void': return name, '', 0
    else: s, _, g = b
    if arr: raise SystemExit(f'array of pointers {name}')
    if not stars and b and types.get(resolve(tn)) is not None and types[resolve(tn)].get('category') in ('struct', 'union'): err('struct-by-value', name)
    return name, g, s
def same(a, b):
    if a == b: return True
    bn = b.lstrip('*[]0123456789'); fb = GT.get(bn)
    return bool(fb and fb['Kind'] == 'alias' and a == b[:len(b)-len(bn)] + fb['Alias'])
mx = 0
for n, origin in sorted(req_cmds.items()):
    c = cmd_of(n)
    if c is None: continue
    g = n[2:]
    if g not in GF: err('cmd-missing', f'{n} {origin}'); continue
    f = GF[g]; stat['command'] += 1
    ps = [goparam(p) for p in c.findall('param') if api_ok(p)]
    mx = max(mx, len(ps))
    if len(ps) != len(f['Params']): err('cmd-params', n); continue
    for (pn, pg, sz), gp in zip(ps, f['Params']):
        if not same(gp['Type'], pg) or gp['Size'] != sz: err('cmd-param', f'{n}.{pn}: Go {gp["Type"]} want {pg}')
        if gp['Name'] not in (pn, 'x' + pn): err('cmd-param-name', f'{n}.{pn} {gp["Name"]}')
    rn, rg, _ = goparam(c.find('proto'))
    if (f['Ret'] or '') != rg: err('cmd-ret', f'{n}: Go {f["Ret"]} want {rg}')
    # body
    b = f['Body']
    if '//go:noinline' not in f['Doc']: err('noinline', n)
    if f'if p{g} == 0 {{\n\t\tunresolved("{n}")' not in b: err('guard', n)
    m = re.search(r'\.Call(\d+)\((\w+)(?:, (.*))?\)\n', b)
    if not m or int(m[1]) != len(ps) or m[2] != 'p' + g: err('call', n); continue
    args = [] if not m[3] else [a.strip() for a in re.split(r', (?![^()]*\))', m[3])]
    if len(args) != len(ps): err('callargs', n); continue
    km = re.search(r'Kinds: ([^}]*)\}', b) or re.search(r'resultFrame\((ccall[^)]*)\)', b); K = 0
    if km:
        for term in km[1].split('|'):
            t2 = re.fullmatch(r'\s*ccall\.(\w+)\s*(?:<<\s*(\d+))?\s*', term); assert t2, (n, km[1]); K |= KIND[t2[1]] << int(t2[2] or 0)
    narrow = rg == '' or rg not in ('float32', 'float64') and {**GT}.get(rg, {}).get('Size', 8 if rg in ('uintptr', 'uint64', 'int64', 'unsafe.Pointer') else 4) <= 4
    if (K >> 60 & 1) != narrow: err('result32', f'{n} returns {rg or "nothing"}')
    if not narrow and 'resultFrame(' not in b: err('result32', f'{n}: a wide result needs resultFrame')
    K &= (1 << 60) - 1
    intn = fln = 0
    for i, ((pn, pg, sz), a, gp) in enumerate(zip(ps, args, f['Params'])):
        nm = gp['Name']; k = K >> (4 * i) & 15
        isp = pg.startswith('*') or pg == 'unsafe.Pointer'
        if pg in ('float32', 'float64'):
            conv = 'F32' if pg == 'float32' else 'F64'
            if a != f'c{i}' or f'c{i} := ccall.{conv}({nm})' not in b: err('float', f'{n}.{pn} {a}')
            if k != KIND['Float32' if pg == 'float32' else 'Float64']: err('kinds', f'{n}.{pn}')
            fln += 1
        else:
            want = {f'uintptr({nm})', nm} if not pg.startswith('*') else {f'uintptr(unsafe.Pointer({nm}))'}
            if a not in want: err('arg', f'{n}.{pn}: {a}')
            wk = {8: 0, 4: 1, 2: 2, 1: 3}[sz]
            if intn >= 8 and k != wk: err('kinds', f'{n}.{pn}: kind {k} want {wk}')
            if intn < 8 and k not in (0, wk): err('kinds', f'{n}.{pn}: kind {k} want {wk}')
            intn += 1
        if isp:
            stat['pointer param'] += 1
            kept = f'keep({nm})' if pg == 'unsafe.Pointer' else f'keep(unsafe.Pointer({nm}))'
            if kept not in b[b.index('.Call'):]: err('keepalive', f'{n}.{pn}')
    if K >> (4 * len(ps)): err('kinds', f'{n}: kinds past the last argument')
    # table
    if n not in procs: err('proc-missing', n); continue
    var, lvl, ver = procs[n]
    if var != 'p' + g: err('proc-var', n)
    first = decl(c.findall('param')[0])[0] if ps else None
    # by the handle's ancestry in the registry
    def dev(h):
        while h:
            if h == 'VkDevice': return True
            t = types.get(resolve(h)); h = t.get('parent') if t is not None else None
        return False
    disp = first and types.get(first) is not None and types[first].get('category') == 'handle' and 'NON_DISPATCHABLE' not in ''.join(types[first].itertext())
    glob = n in ('vkCreateInstance', 'vkEnumerateInstanceExtensionProperties', 'vkEnumerateInstanceLayerProperties', 'vkEnumerateInstanceVersion', 'vkGetInstanceProcAddr') 
    want = 'levelGlobal' if glob or not disp else 'levelDevice' if dev(first) else 'levelInstance'
    if lvl != want: err('level', f'{n}: Go {lvl} want {want} ({first})')
    wv = float(origin.split()[1]) if origin.startswith('Vulkan ') else 0
    if float(ver) != wv: err('version', f'{n}: {ver} want {wv}')
    if f'{g} is {n}, from {origin}.' not in f['Doc']: err('doc', n)
hand = {'NewCallback','MakeAPIVersion','APIVersionMajor','APIVersionMinor','APIVersionPatch','Str','Strs','GoStr','Init','InitInstance','InitDevice','Load','MissingBelow','Supported','MustSupport'}
for g in GF:
    if 'vk' + g not in req_cmds and g not in hand and g[0].isupper(): err('extra-func', g)
for n in procs:
    if n not in req_cmds: err('extra-proc', n)
print(dict(stat)); print('extensions', len(sel_ext), 'left out', [x.get('name') for x in skipped_ext], 'max params', mx)
print('macros the features require, no Go declaration:', macros)
for k in sorted(bad): print(f'\n{k}: {len(bad[k])}'); [print('   ', m) for m in bad[k][:int(sys.argv[4]) if len(sys.argv) > 4 else 12]]
sys.exit(1 if bad else 0)
