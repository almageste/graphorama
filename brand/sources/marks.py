import math, json, sys
from shapely.geometry import Point, Polygon, box
from shapely.ops import unary_union
from shapely import affinity
R=34; W=12
def G(cx=50,cy=50):
    ring=Point(cx,cy).buffer(R+W/2,24).difference(Point(cx,cy).buffer(R-W/2,24))
    a=math.radians(45)
    wedge=Polygon([(cx,cy),(cx+200,cy),(cx+200*math.cos(a),cy-200*math.sin(a))])
    g=ring.difference(wedge)
    bar=box(cx+12,cy-W/2,cx+R+W/2,cy+W/2)
    return unary_union([g,bar])
def dot(cx=50,cy=50,r=6.5): return Point(cx,cy).buffer(r,16)
def path(geom):
    gs=getattr(geom,'geoms',[geom]); out=[]
    for p in gs:
        if p.is_empty or p.geom_type!='Polygon': continue
        for ring in [p.exterior,*p.interiors]:
            c=list(ring.coords)[:-1]
            out.append('M'+' '.join(f'{x:.2f} {y:.2f}' for x,y in c)+'Z')
    return ''.join(out)
V={}
g=G(); d=dot()
# A only (reference)
V['rotonde']={'ink':path(g),'acc':path(d)}
def split(plate):
    return {'ink':path(g.difference(plate).union(plate.difference(g).difference(d))),'acc':path(d.difference(plate)),'acc2':path(d.intersection(plate)),'mono':path(g.difference(plate).union(plate.difference(g).difference(d)).union(d.difference(plate)))}
V['demi']=split(box(50,4,96,96))
V['demi_petit']={'ink':path(g.difference(box(50,4,96,96)).union(box(50,4,96,96).difference(g))),'acc':'','mono':path(g.difference(box(50,4,96,96)).union(box(50,4,96,96).difference(g)))}
V['horizon']=split(box(4,50,96,96))
pl=box(56,56,96,96)
V['plaque']={'ink':path(g.difference(pl)),'acc':path(pl.difference(g).union(d)),'mono':path(g.difference(pl).union(pl.difference(g)).union(d))}
json.dump(V,open(sys.argv[1],'w'))
