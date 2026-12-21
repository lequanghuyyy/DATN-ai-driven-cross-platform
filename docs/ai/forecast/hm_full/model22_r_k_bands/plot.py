"""Plot the paired confidence bands. Run bands.py first."""
from pathlib import Path
import csv
from fractions import Fraction
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.ticker import FuncFormatter
from matplotlib.lines import Line2D
from matplotlib.patches import Patch
import numpy as np

p=Path(__file__).resolve().parent
with (p/"bands.csv").open(encoding="utf-8-sig") as src:
    rows=[t for t in csv.DictReader(src) if int(t["block"])==14]
ink, muted, line, fill, win, lose = "#172D42", "#465D71", "#125575", "#DCEAF1", "#007762", "#AD4617"
plt.rcParams.update({"font.family":"DejaVu Sans","font.size":10,"text.color":ink,
                     "axes.labelcolor":muted,"xtick.color":muted,"ytick.color":muted})
fig,axs=plt.subplots(2,2,figsize=(13,8.7))
fig.subplots_adjust(left=.087,right=.969,bottom=.125,top=.774,hspace=.52,wspace=.235)
fig.text(.042,.947,"LightGBM so với Mean7 khi chi phí bán vượt thay đổi",fontsize=19,weight="bold")
fig.text(.042,.903,"Chênh lệch điểm trên một triệu yêu cầu, tính bằng điểm LightGBM trừ điểm Mean7. Giá trị âm có lợi cho LightGBM.",fontsize=11)
legend=[Line2D([0],[0],color=line,lw=2,label="Chênh lệch quan sát"),
        Patch(facecolor=fill,label="Dải đồng thời 95%"),
        Line2D([0],[0],color=win,lw=3,label="Cả dải ủng hộ LightGBM"),
        Line2D([0],[0],color=lose,lw=3,label="Cả dải ủng hộ Mean7")]
fig.legend(handles=legend,frameon=False,loc="upper left",bbox_to_anchor=(.036,.885),ncol=4,fontsize=10)
for i,(window,n) in enumerate([("last224",8976149),("all",31788324)]):
    for j,rule in enumerate(("A","B")):
        ax=axs[i,j]
        title=("224 ngày kiểm tra" if i==0 else "734 ngày toàn kỳ")+("  ·  Giữ k từ r = 3" if j==0 else "  ·  Chọn k theo r")
        ax.set_title(title,loc="left",fontsize=12,pad=12,fontweight="bold",color=ink)
        ax.spines[:].set_visible(False)
        ax.set_axisbelow(True)
        ax.grid(axis="y",c="#E5EBF0",lw=.8)
        ax.tick_params(length=0,pad=6)
        ax.axhline(0,color=ink,lw=.95,ls=(0,(3,2)),zorder=3)
        for piece in rows:
            if piece["window"]!=window or piece["rule"]!=rule:
                continue
            lo=float(Fraction(piece["lower"]))
            hi=36 if piece["upper"]=="inf" else float(Fraction(piece["upper"]))
            roots=[float(t) for t in piece["roots"].split("|") if t]
            r=np.unique(np.r_[np.linspace(lo,hi,501),roots])
            a,b,c,q,x,y=[float(piece[t]) for t in ("var_over","cov","var_gap","critical","slope","intercept")]
            delta=(x*r+y)*1e6/n
            margin=q*np.sqrt(a*r*r+2*b*r+c)*1e6/n
            ax.fill_between(r,delta-margin,delta+margin,color=fill,zorder=1,lw=0)
            ax.plot(r,delta,c=line,lw=1.8,zorder=4)
            for color,mask in [(win,delta+margin<=0),(lose,delta-margin>=0)]:
                ax.plot(r,np.where(mask,delta,np.nan),c=color,lw=2.8,zorder=5)
            if hi==36:
                x0=roots[-1]
                clr=win if j==1 else lose
                ax.axvline(x0,color=clr,lw=1,ls=":",zorder=6)
                ax.text(x0+.45,.92 if j==0 else .09,("r ≈ %.2f"%x0).replace(".",","),color=clr,transform=ax.get_xaxis_transform(),weight="bold")
        ax.set_xlim(0,36)
        ax.set_xticks([0,3,5,10,15,20,25,30,35])
        ax.yaxis.set_major_formatter(FuncFormatter(lambda t,_:f"{t:,.0f}".replace(",",".")))
        if i==1:
            ax.set_xlabel("Tỷ lệ chi phí r",labelpad=9)
fig.text(.042,.035,"Dải xấp xỉ từ 49.999 mẫu bootstrap khối 14 ngày. Hệ số k được chọn trên 8 đợt đầu. Đường đứt đoạn tại các lần đổi k.",color=muted)
fig.savefig(p/"sensitivity.png",dpi=160)
fig.savefig(p/"sensitivity.pdf")
