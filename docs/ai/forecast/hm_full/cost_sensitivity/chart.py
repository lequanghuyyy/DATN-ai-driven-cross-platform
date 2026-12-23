"""Make a static comparison of exact optima. Requires matplotlib 3.8.2."""
from sensitivity import HERE, read, F
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.ticker import NullLocator

LABELS = {"shared": "Luôn chung", "private": "Luôn riêng", "mean7": "Mean7",
          "poisson": "P", "lightgbm": "LightGBM", "nb2": "NB2"}
COLORS = {"shared": "#536479", "private": "#61447e", "mean7": "#116b61",
          "poisson": "#a34d16", "lightgbm": "#195599", "nb2": "#883861"}


def draw():
    d = read(HERE/"intervals.json")["20"]["all"]
    fig, panels = plt.subplots(2, 1, figsize=(12, 6.6))
    fig.subplots_adjust(left=.167, right=.955, top=.79, bottom=.175, hspace=.95)
    fig.text(.035,.93,"Khi nào phương án có chi phí thấp nhất thay đổi?",size=19,
             color="#12243b",weight="bold")
    fig.text(.036,.883,"H&M   /   734 ngày   /   Luật Go với k = 20   /   Trễ 300 giây   /   Không điều chuyển",
             color="#475e74",size=11)
    for ax, (loss, title, left, end, ticks) in zip(panels, (
        ("net","Mất bán tính bằng số chiếc hụt giao ròng",.45,95,[.5,1,2,5,10,20,50,90]),
        ("blocked","Mất bán tính bằng số lượt bị chặn khi còn tồn",32,1600,[40,60,100,200,400,800,1500]),
    )):
        ax.set_xscale("log")
        ax.set_xlim(left,end)
        ax.set_ylim(-.6,1.85)
        ax.set_title(title,loc="left",pad=12,fontsize=13,weight="bold",color="#12243b")
        for y,group in ((1,"four"),(0,"six")):
            for method,(lo,hi) in d[loss][group]["optimal_closed"].items():
                a = max(left,float(F(lo)))
                b = float(F(hi)) if hi else end
                ax.barh(y,b-a,left=a,height=.46,color=COLORS[method],linewidth=0)
                ax.text((a*b)**.5,y,LABELS[method],color="white",ha="center",va="center",
                        fontsize=10,weight="bold")
                if hi:
                    ax.plot([b,b],[y+.22,y+.32],color="#33445c",lw=1)
                    ax.text(b,y+.35,f"{b:.3f}".replace(".",","),ha="center",va="bottom",
                            fontsize=9.2,color="#233854")
        ax.set_yticks([1,0],["4 mô hình","Thêm 2 đối chứng"])
        ax.set_xticks(ticks,[str(t).replace(".",",") for t in ticks])
        ax.xaxis.set_minor_locator(NullLocator())
        ax.tick_params(length=0,pad=7,labelsize=10,colors="#344c64")
        ax.spines[:].set_visible(False)
        ax.set_axisbelow(True)
        ax.grid(axis="x",color="#e2e9f0",lw=.8)
    fig.text(.035,.069,"r là chi phí một chiếc bán vượt chia cho chi phí một đơn vị mất bán. P là Poisson.",
             size=10,color="#33445c")
    fig.text(.035,.031,"Hai trục r dùng thang log khác nhau. Màu đầu kéo về r = 0, màu cuối tiếp tục đến vô hạn. Hai bên hòa tại mốc đổi.",
             size=10,color="#33445c")
    fig.savefig(HERE/"cost-ranges.png",dpi=160,facecolor="white")


if __name__ == "__main__":
    draw()
