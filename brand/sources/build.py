import json, os, sys
V=json.load(open('marks.json')); W=json.load(open('word600.json'))
INK,ACC,PAP='#16161A','#D7372B','#FAFAF7'
out=sys.argv[1]; os.makedirs(out,exist_ok=True)
def sym(v,ink,acc,mono=False):
    if mono: return f'<path fill-rule="evenodd" fill="{ink}" d="{v.get("mono",v["ink"]+v["acc"])}"/>'
    s=f'<path fill-rule="evenodd" fill="{ink}" d="{v["ink"]}"/><path fill-rule="evenodd" fill="{acc}" d="{v["acc"]}"/>'
    if 'acc2' in v: s+=f'<path fill="{acc}" d="{v["acc2"]}"/>'
    return s
s=38/W['xh']; base=69
def word(fill,x0,b=None,k=1): return f'<path fill="{fill}" transform="translate({x0:.2f} {b or base}) scale({s*k:.5f})" d="{W["d"]}"/>'
ww=W['w']*s
def svg(vb,body,title): return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="{vb}" role="img"><title>{title}</title>{body}</svg>\n'
v=V['demi']; files={}
files['graphorama-symbol.svg']=svg('0 0 100 100',sym(v,INK,ACC),'Graphorama')
files['graphorama-symbol-mono.svg']=svg('0 0 100 100',sym(v,INK,INK,True),'Graphorama')
files['graphorama-symbol-inverted.svg']=svg('0 0 100 100',sym(v,PAP,ACC),'Graphorama')
files['graphorama-symbol-inverted-mono.svg']=svg('0 0 100 100',sym(v,PAP,PAP,True),'Graphorama')
L=f'6 0 {round(116+ww+8-6)} 100'
files['graphorama-logo.svg']=svg(L,sym(v,INK,ACC)+word(INK,116),'Graphorama')
files['graphorama-logo-mono.svg']=svg(L,sym(v,INK,INK,True)+word(INK,116),'Graphorama')
files['graphorama-logo-inverted.svg']=svg(L,sym(v,PAP,ACC)+word(PAP,116),'Graphorama')
# stacked
sc=0.46; wx=53-ww*sc/2
files['graphorama-logo-square.svg']=svg(f'{min(4,wx)-6:.1f} 0 {max(96,ww*sc)+12:.1f} 140',sym(v,INK,ACC)+word(INK,wx,126,sc),'Graphorama')
vp=V['demi_petit']
files['graphorama-symbol-small.svg']=svg('0 0 100 100',sym(vp,INK,INK,True),'Graphorama')
files['graphorama-symbol-small-inverted.svg']=svg('0 0 100 100',sym(vp,PAP,PAP,True),'Graphorama')
fav=f'<style>.i{{fill:{INK}}}@media (prefers-color-scheme:dark){{.i{{fill:{PAP}}}}}</style><path class="i" fill-rule="evenodd" d="{vp["mono"]}"/>'
files['favicon.svg']=svg('2 2 96 96',fav,'Graphorama')
for k,c in files.items(): open(os.path.join(out,k),'w').write(c)
json.dump({'L':L,'ww':ww},open('meta.json','w'))
print({k:len(c) for k,c in files.items()})
