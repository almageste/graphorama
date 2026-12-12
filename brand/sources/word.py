import sys, json
from fontTools.ttLib import TTFont
from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
import uharfbuzz as hb
fp=sys.argv[1]; text=sys.argv[2]; track=float(sys.argv[3])
f=TTFont(fp); gs=f.getGlyphSet(); upm=f['head'].unitsPerEm
blob=hb.Blob.from_file_path(fp); face=hb.Face(blob); font=hb.Font(face)
buf=hb.Buffer(); buf.add_str(text); buf.guess_segment_properties(); hb.shape(font,buf,{"kern":True,"liga":False})
order=f.getGlyphOrder(); x=0; d=[]
for info,pos in zip(buf.glyph_infos,buf.glyph_positions):
    name=order[info.codepoint]; pen=SVGPathPen(gs)
    gs[name].draw(TransformPen(pen,(1,0,0,-1,x+pos.x_offset,0)))
    d.append(pen.getCommands()); x+=pos.x_advance+track*upm
os2=f['OS/2']
print(json.dumps({'d':' '.join(d),'w':x-track*upm,'upm':upm,'xh':os2.sxHeight,'asc':os2.sTypoAscender,'desc':os2.sTypoDescender}))
