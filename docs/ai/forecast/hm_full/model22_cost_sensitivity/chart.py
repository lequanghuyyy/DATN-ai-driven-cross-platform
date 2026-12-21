"""Static report figure. X coordinates are score deltas per 1,000 requests."""
from analyze import HERE,read,METHODS
import matplotlib
matplotlib.use("Agg")
import matplotlib.pyplot as plt
from matplotlib.ticker import MaxNLocator,FuncFormatter

def draw():
    data=read(HERE/"tests.json")["rows"]
    tests=[row for row in data if row["block"]==14 and row["from_k"]!=row["to_k"]]
    fig,axes=plt.subplots(2,2,figsize=(12,7.2))
    fig.subplots_adjust(top=.80,bottom=.17,left=.125,right=.965,hspace=.57,wspace=.36)
    ink="#152d42"
    fig.text(.035,.925,"Đổi hệ số quyết định từ 20 xuống 3",size=20,color=ink,weight="bold")
    fig.text(.036,.873,"H&M   /   734 ngày   /   Chênh lệch điểm trên 1.000 yêu cầu, lấy k = 3 trừ k = 20",size=12,color="#3d566a")
    for i,loss in enumerate(("net","blocked")):
        same=[v for v in tests if v["loss"]==loss]
        lower=min(0,min(z["low95_per_1000"] for z in same))
        upper=max(0,max(z["high95_per_1000"] for z in same))
        pad=.09*(upper-lower)
        for j,r in enumerate((3,20)):
            ax=axes[i,j]
            title="Hụt giao ròng" if not i else "Chặn khi còn hàng"
            ax.set_title(f"{title}   ·   r = {r}",loc="left",color=ink,weight="bold",size=12,pad=8)
            ax.set_xlim(lower-pad,upper+pad)
            ax.set_ylim(3.55,-.55)
            ax.set_yticks(range(4),["Mean7","Poisson 22","NB2 22","LightGBM 22"])
            ax.xaxis.set_major_locator(MaxNLocator(5))
            ax.xaxis.set_major_formatter(FuncFormatter(lambda v,_:f"{v:g}".replace(".",",")))
            ax.tick_params(length=0,pad=6,colors=ink)
            for spine in ax.spines.values():
                spine.set_visible(False)
            ax.grid(axis="x",color="#e1e9ef",lw=.8)
            ax.axvline(0,color="#4a6070",lw=1.1)
            for v in same:
                if v["r"]!=r:
                    continue
                y=METHODS.index(v["from_model"])
                color="#087565" if v["per_1000"]<0 else "#b34a22"
                ax.plot([v["low95_per_1000"],v["high95_per_1000"]],[y,y],lw=2.4,color=color)
                ax.plot(v["per_1000"],y,marker="o",ms=8,mew=1.7,mfc=color if v["reject"] else "white",mec=color)
    fig.text(.036,.071,"Âm thuận lợi cho k = 3. Dương thuận lợi cho k = 20. Đoạn ngang là khoảng tin cậy riêng 95% với khối 14 ngày.",color=ink,size=10.5)
    fig.text(.036,.034,"Chấm đặc khi p Holm ≤ 0,05 cho tổng điểm. Hai hàng dùng thang đo khác nhau.",color=ink,size=10.5)
    fig.savefig(HERE/"change-k.png",dpi=145,facecolor="white")
    plt.close(fig)


if __name__=="__main__":
    draw()
