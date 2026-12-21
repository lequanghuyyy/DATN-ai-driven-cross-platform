"""Máy mô phỏng theo sự kiện cho một SKU bán trên nhiều kênh, có độ trễ đồng bộ (bản AI-02).

Chép từ ai01/may_mo_phong.py. Phần thêm cho AI-02 (cách giữ phần riêng của từng kênh khi đang chia riêng):
  - Đầu kỳ (pp[12]): 0 chia lại theo tỉ lệ bán (như AI-01), 1 GIỮ NGUYÊN phần của hôm trước như sản phẩm hiện tại
    (bán thì chỉ trừ phần của kênh bán; hàng nhập thêm chia theo tỉ lệ của lần chia đầu), 2 chia lại tối ưu theo dự báo
    (từng chiếc giao cho kênh có xác suất bán được chiếc đó cao nhất; đủ hàng thì mỗi kênh ít nhất 1).
  - Chuyển buổi sáng như AI-02 của sản phẩm (pp[13] = ngưỡng lợi ích, < 0 là tắt): một cặp kênh, tối đa pp[14] chiếc,
    kênh nguồn giữ ít nhất pp[15], lợi ích tính bằng Poisson(tổng dự báo × tỉ lệ kênh) như sku_transfer.go.
  - Chuyển trong ngày (pp[1] > 0) gọi khi một kênh còn <= pp[16] chiếc. pp[16] = 0 trùng hẳn AI-01 (chỉ gọi khi hết).

THẬT    : số bán mỗi ngày của từng nơi bán (lấy làm nhu cầu).
GIẢ LẬP : mức tồn, lịch nhập 14 ngày, giờ đặt đơn trong ngày, độ trễ, sự cố mất kết nối.

Cách nhìn của từng kênh
  - Kênh nhận đơn nếu số nó đang hiện >= 1, và tự trừ số của mình ngay.
  - Hệ thống biết đơn sau I (đọc đơn), rồi đẩy thay đổi sang kênh khác, kênh đó áp dụng sau P (đẩy tồn). Độ trễ thấy nhau L = I + P.
  - Tồn chung: mỗi đơn hệ thống biết -> trừ 1 ở mọi kênh còn lại.
  - Tồn riêng: mỗi kênh có phần riêng, đơn ở kênh này không đụng kênh khác. Chuyển phần: giảm nguồn (P), đọc lại (I), tăng đích (P).
  - Mất kết nối kênh f trong [a, b): lệnh đẩy tới f và đơn đọc từ f bị dồn lại tới b. Khách vẫn mua trên f theo số cũ.
Đơn được nhận khi kho thật đã hết = bán vượt (phải hủy).
"""
import math
import numpy as np
from numba import njit, prange

E_ING, E_DELTA, E_DEC, E_CONF, E_DET, E_REC = 1, 2, 3, 4, 5, 6
NOUT = 12   # 0 nhu cầu, 1 giao được, 2 bán vượt, 3 bị chặn khi kho còn, 4 từ chối vì hết thật, 5 ngày riêng, 6 chung->riêng, 7 riêng->chung, 8 lượt ghi kênh, 9 lần chuyển phần trong ngày, 10 lần chuyển buổi sáng, 11 số chiếc chuyển buổi sáng
# tham số chính sách pp: 0 loại, 1 tự chuyển, 2 phản ứng sự cố, 3 K, 4 K2, 5 p_cao, 6 p_thap, 7 c_o, 8 h, 9 gamma, 10 eps, 11 thời gian sự cố giả định,
#   12 cách làm đầu kỳ khi đang riêng (0 chia lại, 1 giữ nguyên, 2 tối ưu), 13 ngưỡng chuyển buổi sáng (< 0 tắt), 14 số chiếc tối đa, 15 nguồn giữ lại, 16 mức gọi chuyển trong ngày
# loại: 0 luôn chung, 1 luôn riêng, 2 ngưỡng tồn, 3 ngưỡng xác suất chạm tồn, 4 luật chi phí có tính độ trễ (bản 1), 5 bản 2 (thêm phần chiếc cuối), 6 bản 3 (thêm tốc độ bán có điều kiện)
# tham số kịch bản sc: 0 lo, 1 hi, 2 dồn đơn, 3 I, 4 P, 5 xác suất ngày có sự cố, 6 thời lượng sự cố, 7 thời gian phát hiện


@njit(cache=True)
def hpush(ht, hq, hk, hc, hv, n, t, q, k, c, v):
    i = n
    while i > 0:
        p = (i - 1) >> 1
        if ht[p] < t or (ht[p] == t and hq[p] < q):
            break
        ht[i] = ht[p]; hq[i] = hq[p]; hk[i] = hk[p]; hc[i] = hc[p]; hv[i] = hv[p]
        i = p
    ht[i] = t; hq[i] = q; hk[i] = k; hc[i] = c; hv[i] = v
    return n + 1


@njit(cache=True)
def hpop(ht, hq, hk, hc, hv, n):
    n -= 1
    if n > 0:
        t = ht[n]; q = hq[n]; k = hk[n]; c = hc[n]; v = hv[n]
        i = 0
        while True:
            l = 2 * i + 1
            if l >= n:
                break
            m = l
            r = l + 1
            if r < n and (ht[r] < ht[l] or (ht[r] == ht[l] and hq[r] < hq[l])):
                m = r
            if ht[m] < t or (ht[m] == t and hq[m] < q):
                ht[i] = ht[m]; hq[i] = hq[m]; hk[i] = hk[m]; hc[i] = hc[m]; hv[i] = hv[m]
                i = m
            else:
                break
        ht[i] = t; hq[i] = q; hk[i] = k; hc[i] = c; hv[i] = v
    return n


@njit(cache=True)
def dist(mu, al, S):
    """Trả về (P(D >= S), E[min(D, S)]) với D ~ Poisson(mu) nếu al = 0, ngược lại nhị thức âm NB2(mu, al)."""
    if S <= 0:
        return 1.0, 0.0
    if not (mu > 1e-12):
        return 0.0, 0.0
    sd = math.sqrt(mu + al * mu * mu)
    hi = int(mu + 12.0 * sd + 10.0)
    if S > hi:
        return 0.0, mu
    lo = int(mu - 12.0 * sd - 1.0)
    if lo < 0:
        lo = 0
    if S <= lo:
        return 1.0, float(S)
    k0 = int(mu)
    if k0 < lo:
        k0 = lo
    nb = al > 1e-9
    if nb:
        r = 1.0 / al
        q = mu / (r + mu)
        lp = math.lgamma(k0 + r) - math.lgamma(r) - math.lgamma(k0 + 1.0) + r * math.log(r / (r + mu)) + k0 * math.log(q)
    else:
        r = 0.0; q = 0.0
        lp = k0 * math.log(mu) - mu - math.lgamma(k0 + 1.0)
    p0 = math.exp(lp)
    below = 0.0; kb = 0.0; above = 0.0
    p = p0; k = k0
    while k <= hi or (p > 1e-15 and k < hi + 200000):   # đuôi nặng (alpha lớn): cộng tiếp tới khi số hạng không đáng kể
        if k < S:
            below += p; kb += k * p
        else:
            above += p
        k += 1
        p *= ((k - 1 + r) / k * q) if nb else (mu / k)
        if p < 1e-300:
            break
    p = p0; k = k0
    while k > lo:
        p *= (k / ((k - 1 + r) * q)) if nb else (k / mu)
        k -= 1
        if k < S:
            below += p; kb += k * p
        else:
            above += p
        if p < 1e-300:
            break
    tot = below + above
    if tot <= 0.0:
        return (1.0, float(S)) if S <= mu else (0.0, mu)
    return above / tot, (kb + S * above) / tot


@njit(cache=True)
def split_quota(S, w, C, q, fr):
    """Chia S chiếc: đủ hàng thì mỗi kênh ít nhất 1, phần còn lại theo tỉ lệ w, làm tròn giữ nguyên tổng."""
    if S >= C:
        rem = S - C
        tot = 0
        for c in range(C):
            x = rem * w[c]
            q[c] = 1 + int(x); fr[c] = x - int(x); tot += q[c]
        left = S - tot
    else:
        for c in range(C):
            q[c] = 0; fr[c] = w[c]
        left = S
    while left > 0:
        k = 0
        for c in range(1, C):
            if fr[c] > fr[k]:
                k = c
        q[k] += 1; fr[k] = -1.0; left -= 1


@njit(cache=True)
def sf_tab(mu, al, K, out):
    """out[k] = P(D >= k), k = 0..K; D ~ Poisson(mu) nếu al = 0, ngược lại NB2(mu, al). Trả về chỉ số lớn nhất còn ý nghĩa."""
    out[0] = 1.0
    if K <= 0:
        return 0
    if not (mu > 1e-12):
        for k in range(1, K + 1):
            out[k] = 0.0
        return 0
    nb = al > 1e-9
    r = 1.0 / al if nb else 0.0
    q = mu / (r + mu) if nb else 0.0
    lp = r * math.log(r / (r + mu)) if nb else -mu
    cdf = 0.0
    top = K
    for k in range(0, K):
        cdf += math.exp(lp)
        v = 1.0 - cdf
        if v < 0.0:
            v = 0.0
        out[k + 1] = v
        lp += math.log((k + r) / (k + 1.0) * q) if nb else math.log(mu / (k + 1.0))
        if k > mu and v < 1e-13:
            top = k + 1
            for j in range(k + 2, K + 1):
                out[j] = 0.0
            break
    return top


@njit(cache=True)
def alloc_prop(n, wt, C, q, fr):
    """Chia n chiếc theo tỉ lệ wt, làm tròn theo phần dư lớn nhất (giống QuotaPolicy.Allocate, không có mức tối thiểu)."""
    tw = 0.0
    for c in range(C):
        tw += wt[c]
    if tw <= 0.0:
        for c in range(C):
            q[c] = 0
        return
    tot = 0
    for c in range(C):
        x = n * wt[c] / tw
        q[c] = int(x); fr[c] = x - int(x); tot += q[c]
    left = n - tot
    while left > 0:
        k = 0
        for c in range(1, C):
            if fr[c] > fr[k]:
                k = c
        q[k] += 1; fr[k] = -1.0; left -= 1


@njit(cache=True)
def alloc_opt(S, mu, al, w, C, q, fr, tab):
    """Chia S chiếc tối ưu theo dự báo: đủ hàng thì mỗi kênh 1, rồi từng chiếc giao cho kênh có P(D_c >= q_c + 1) lớn nhất
    (tối đa hoá tổng số bán kỳ vọng khi không chuyển trong ngày). Hết chênh lệch đáng kể thì chia phần còn lại theo tỉ lệ."""
    if not (mu == mu) or mu <= 0.0:
        split_quota(S, w, C, q, fr)
        return
    if S >= C:
        for c in range(C):
            q[c] = 1
        left = S - C
    else:
        for c in range(C):
            q[c] = 0
        left = S
    K = tab.shape[1] - 1
    top = np.zeros(C, np.int64)
    for c in range(C):
        kk = S + 1 if S + 1 < K else K
        top[c] = sf_tab(mu * w[c], al, kk, tab[c])
    while left > 0:
        b = -1; g = 1e-12
        for c in range(C):
            nx = q[c] + 1
            v = tab[c, nx] if nx <= top[c] else 0.0
            if v > g or (b >= 0 and v == g and w[c] > w[b]):
                g = v; b = c
        if b < 0:
            extra = np.zeros(C, np.int64)
            alloc_prop(left, w, C, extra, fr)
            for c in range(C):
                q[c] += extra[c]
            return
        q[b] += 1; left -= 1


@njit(cache=True)
def emin(tabc, topc, n):
    """E[min(D, n)] = sum_{k=1..n} P(D >= k) từ bảng P(D >= k)."""
    s = 0.0
    m = n if n < topc else topc
    for k in range(1, m + 1):
        s += tabc[k]
    return s


@njit(cache=True)
def morning_transfer(Q, mu, w, C, tau, maxn, keep, tab):
    """Luật AI-02 của sản phẩm: chọn một cặp (nguồn a, đích b) và n <= maxn chiếc, nguồn giữ ít nhất keep, sao cho tổng số bán
    kỳ vọng Poisson(mu * w_c) tăng nhiều nhất; hoà thì ít chiếc hơn, rồi chỉ số nhỏ hơn. Chuyển nếu lợi ích >= tau.
    Trả về số chiếc đã chuyển (0 nếu giữ nguyên)."""
    if not (mu == mu) or mu <= 0.0:
        return 0
    K = tab.shape[1] - 1
    top = np.zeros(C, np.int64)
    for c in range(C):
        kk = Q[c] + maxn + 1
        if kk > K:
            kk = K
        top[c] = sf_tab(mu * w[c], 0.0, kk, tab[c])
    bg = 0.0; ba = -1; bb = -1; bn = 0
    for a in range(C):
        for b in range(C):
            if a == b:
                continue
            nmax = maxn if maxn < Q[a] - keep else Q[a] - keep
            for n in range(1, nmax + 1):
                g = emin(tab[a], top[a], Q[a] - n) + emin(tab[b], top[b], Q[b] + n) - emin(tab[a], top[a], Q[a]) - emin(tab[b], top[b], Q[b])
                # như skuBestTransfer: hoà (trong 1e-10) thì ít chiếc hơn, rồi nguồn nhỏ hơn, rồi đích nhỏ hơn
                if ba < 0 or g > bg + 1e-10 or (abs(g - bg) <= 1e-10 and (n < bn or (n == bn and (a < ba or (a == ba and b < bb))))):
                    bg = g; ba = a; bb = b; bn = n
    if ba >= 0 and bg >= tau:
        Q[ba] -= bn; Q[bb] += bn
        return bn
    return 0


@njit(cache=True)
def cost_gap(S, mu, al, w, C, L, co, h, gamma, transfer, q, fr, ver):
    """c_o * (bán vượt kỳ vọng nếu để chung) - (số bán mất kỳ vọng nếu chia riêng). > 0 thì nên chia riêng.
    ver 0: bản 1. ver 1 (bản 2): khi có tự chuyển, số bán mất = phần "chiếc cuối chỉ hiện ở một kênh" + phần chờ chuyển.
    ver 2 (bản 3): như bản 2, và bán vượt tính theo tốc độ bán CÓ ĐIỀU KIỆN là hôm đó bán hết (D = d > S), không theo mức trung bình."""
    pge, emin = dist(mu, al, S)
    pgt, _ = dist(mu, al, S + 1)
    nb = al > 1e-9
    r = 1.0 / al if nb else 0.0
    qq = mu / (r + mu) if nb else 0.0
    zs = 0.0
    if ver == 2:
        if nb:
            lp = math.lgamma(S + r) - math.lgamma(r) - math.lgamma(S + 1.0) + r * math.log(r / (r + mu)) + S * math.log(qq)
        else:
            lp = S * math.log(mu) - mu - math.lgamma(S + 1.0)
        p = math.exp(lp)
        top = mu + 12.0 * math.sqrt(mu + al * mu * mu) + 10.0
        eo = 0.0
        k = S; j = 0
        while k <= top and j < 200000:
            if j >= 1:
                kap = 0.0
                for c in range(C):
                    a = k * h * w[c] * L
                    b = 1.0 + k * h * (1.0 - w[c]) * L
                    kap += (1.0 - w[c]) * (a if a < b else b)
                eo += p * (j if j < kap else kap)
            if j < 60:
                cj = 0.0
                for c in range(C):
                    cj += w[c] * (1.0 - w[c]) ** (j + 1)
                zs += p * cj
            k += 1; j += 1
            p *= ((k - 1 + r) / k * qq) if nb else (mu / k)
            if k > mu and p < 1e-14:
                break
    else:
        kap = 0.0
        for c in range(C):
            a = mu * h * w[c] * L
            b = 1.0 + mu * h * (1.0 - w[c]) * L
            kap += (1.0 - w[c]) * (a if a < b else b)
        eo = kap * pgt
        ex = mu - emin
        if eo > ex:
            eo = ex
        if ver == 1:
            # chiếc cuối nằm ở kênh a (xác suất ~ w_a); mất nếu mọi yêu cầu còn lại đều tới kênh khác:
            # sum_j P(D = S + j) * sum_a w_a (1 - w_a)^(j + 1)
            p = pge - pgt
            k = S; j = 0
            while p > 1e-12 and j < 200:
                cj = 0.0
                for c in range(C):
                    cj += w[c] * (1.0 - w[c]) ** (j + 1)
                zs += p * cj
                k += 1; j += 1
                p *= ((k - 1 + r) / k * qq) if nb else (mu / k)
    split_quota(S, w, C, q, fr)
    served = 0.0; s2 = 0.0
    for c in range(C):
        pc, ec = dist(mu * w[c], al, q[c])
        served += ec
        x = mu * w[c] * h * 2.0 * L
        y = mu * w[c] - ec
        s2 += pc * (x if x < y else y)
    el = emin - served
    if el < 0.0:
        el = 0.0
    if transfer:
        z = (1.0 - pge) * s2 + zs
        if z < el:
            el = z
    return co * gamma * eo - el


@njit(cache=True)
def decide(prev, S, mu, al, w, C, L, pp, q, fr):
    kind = int(pp[0])
    if kind == 0:
        return 0
    if kind == 1:
        return 1
    if S <= 0:
        return prev
    if kind == 2:
        return 1 if S <= (pp[4] if prev == 1 else pp[3]) else 0
    if not (mu == mu):          # chưa đủ lịch sử để dự báo -> để chung
        return 0
    if kind == 3:
        p, _ = dist(mu, al, S)
        if prev == 1:
            return 1 if p >= pp[6] else 0
        return 1 if p > pp[5] else 0
    g = cost_gap(S, mu, al, w, C, L, pp[7], pp[8], pp[9], pp[1] > 0, q, fr, kind - 4)
    if prev == 1:
        return 1 if g > -pp[10] else 0
    return 1 if g > pp[10] else 0


# trạng thái st: 0 S (kho thật), 1 A (tồn hệ thống biết), 2 chế độ, 3 nhu cầu, 4 giao được, 5 bán vượt, 6 bị chặn, 7 hết thật, 8 lượt ghi, 9 lần chuyển, 10 chung->riêng, 11 riêng->chung
@njit(cache=True)
def day_engine(tm, ch, order, N, st, Vv, Qk, Q, fr, want, ht, hq, hk, hc, hv, w, C, I, P, pp, has_out, f_out, a_out, b_out, DET, mu_t, al_t):
    """Chạy hết một kỳ: các đơn (tm[order[k]], ch[order[k]]) và mọi việc đồng bộ còn dang dở. Vv, Qk, st[2] do nơi gọi đặt sẵn."""
    transfer = pp[1] > 0
    react = int(pp[2])
    rr = int(pp[16])
    S = st[0]; A = st[1]; mode = st[2]
    dem = 0; served = 0; over = 0; blocked = 0; oos = 0; writes = 0; ntr = 0; sw_cs = 0; sw_sc = 0
    nh = 0; seq = 0; in_flight = False; tr_src = -1; tr_dst = 0; tr_n = 0; reacted = False; down = -1; tries = 0
    if has_out and react > 0:
        nh = hpush(ht, hq, hk, hc, hv, nh, a_out + DET, seq, E_DET, f_out, 0); seq += 1
        nh = hpush(ht, hq, hk, hc, hv, nh, b_out, seq, E_REC, f_out, 0); seq += 1
    io = 0
    while True:
        t_o = tm[order[io]] if io < N else 1e18
        t_e = ht[0] if nh > 0 else 1e18
        if t_o >= 1e18 and t_e >= 1e18:
            break
        if t_e <= t_o:
            now = t_e; ek = hk[0]; ec = hc[0]; ev = hv[0]
            nh = hpop(ht, hq, hk, hc, hv, nh)
            chk = False
            if ek == E_DELTA:
                Vv[ec] += ev
            elif ek == E_ING:
                if A >= 1:
                    A -= 1
                    if mode == 0:
                        for c in range(C):
                            if c != ec:
                                x = now + P
                                if has_out and c == f_out and a_out <= x < b_out:
                                    x = b_out
                                nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DELTA, c, -1); seq += 1; writes += 1
                    else:
                        Qk[ec] -= 1
                        if transfer and Qk[ec] <= rr:
                            want[ec] = True
                        chk = True
            elif ek == E_DEC:
                m = Vv[ec] if Vv[ec] < ev else ev
                if m < 0:
                    m = 0
                Vv[ec] -= m
                nh = hpush(ht, hq, hk, hc, hv, nh, now + I, seq, E_CONF, ec, m); seq += 1
            elif ek == E_CONF:
                Qk[ec] += tr_n - ev
                Qk[tr_dst] += ev
                if ev > 0:
                    x = now + P
                    if has_out and tr_dst == f_out and a_out <= x < b_out:
                        x = b_out
                    nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DELTA, tr_dst, ev); seq += 1; writes += 1
                    ntr += 1
                    want[tr_dst] = False
                in_flight = False
                chk = True
            elif ek == E_DET:
                down = ec
                go = False
                if mode == 0 and A >= 1:
                    if react == 1:
                        go = True
                    else:   # luật chi phí trong cửa sổ sự cố giả định: bán vượt tối đa = phần nhu cầu vượt tồn
                        mw = mu_t * (1.0 - now)
                        y = mu_t * pp[11] * pp[8]
                        if y < mw:
                            mw = y
                        if mw == mw and mw > 0:
                            _, em = dist(mw, al_t, A)
                            split_quota(A, w, C, Q, fr)
                            sv = 0.0
                            for c in range(C):
                                _, e1 = dist(mw * w[c], al_t, Q[c])
                                sv += e1
                            go = pp[7] * pp[9] * (mw - em) > (em - sv) + pp[10]
                if go:
                    split_quota(A, w, C, Q, fr)
                    for c in range(C):
                        dlt = Q[c] - A
                        Qk[c] = Q[c]
                        if dlt != 0:
                            x = now + P
                            if c == f_out and a_out <= x < b_out:
                                x = b_out
                            nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DELTA, c, dlt); seq += 1; writes += 1
                    mode = 1; reacted = True; sw_cs += 1
            elif ek == E_REC:
                down = -1
                if reacted:
                    for c in range(C):
                        dlt = A - Qk[c]
                        if dlt != 0:
                            nh = hpush(ht, hq, hk, hc, hv, nh, now + P, seq, E_DELTA, c, dlt); seq += 1; writes += 1
                        want[c] = False
                    mode = 0; reacted = False; sw_sc += 1
                chk = mode == 1
            if chk and mode == 1:
                # kênh bán quá phần của mình (đơn có trước khi phần riêng có hiệu lực): lấy bù từ kênh còn nhiều nhất
                for o in range(C):
                    if in_flight and o == tr_src:
                        continue          # phần đang chuyển đi chưa xác nhận; chờ đọc lại rồi mới kết luận thiếu
                    while Qk[o] < 0:
                        d = -1; mx = 0
                        for c in range(C):
                            if c != o and Qk[c] > mx:
                                mx = Qk[c]; d = c
                        if d < 0:
                            break
                        Qk[d] -= 1; Qk[o] += 1
                        x = now + P
                        if has_out and d == f_out and a_out <= x < b_out:
                            x = b_out
                        nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DELTA, d, -1); seq += 1; writes += 1
                        x = now + P       # sổ của kênh o: bớt âm 1 (kênh vẫn hiện 0, không tạo thêm quyền bán)
                        if has_out and o == f_out and a_out <= x < b_out:
                            x = b_out
                        nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DELTA, o, 1); seq += 1
                if transfer and not in_flight and tries < 8 * (N + 8):
                    dst = -1; best = -1.0
                    for c in range(C):
                        if want[c] and Qk[c] <= rr and c != down and w[c] > best:
                            best = w[c]; dst = c
                    if dst >= 0:
                        src = -1; mx = 0
                        for c in range(C):
                            if c != dst and c != down and Qk[c] > mx:
                                mx = Qk[c]; src = c
                        if src >= 0 and rr > 0:
                            # gọi sớm: đưa cặp (nguồn, đích) về đúng tỉ lệ; đích chưa hết thì không lấy chiếc cuối của nguồn
                            tg2 = int(math.floor((Qk[src] + Qk[dst]) * w[dst] / (w[dst] + w[src]) + 0.5))
                            n = tg2 - Qk[dst]
                            if Qk[dst] <= 0 and n < 1:
                                n = 1
                            lim = Qk[src] if Qk[dst] <= 0 else Qk[src] - 1
                            if n > lim:
                                n = lim
                            if n < 1:
                                want[dst] = False
                                src = -1
                        if src >= 0:
                            if rr == 0:
                                n = int(math.floor(Qk[src] * w[dst] / (w[dst] + w[src]) + 0.5))
                                if n < 1:
                                    n = 1
                                if n > Qk[src]:
                                    n = Qk[src]
                            Qk[src] -= n
                            tr_src = src; tr_dst = dst; tr_n = n; in_flight = True; tries += 1
                            x = now + P
                            if has_out and src == f_out and a_out <= x < b_out:
                                x = b_out
                            nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_DEC, src, n); seq += 1; writes += 1
        else:
            c = ch[order[io]]; io += 1
            dem += 1
            if Vv[c] >= 1:
                Vv[c] -= 1
                if S >= 1:
                    S -= 1; served += 1
                else:
                    over += 1
                x = t_o + I
                if has_out and c == f_out and a_out <= x < b_out:
                    x = b_out
                nh = hpush(ht, hq, hk, hc, hv, nh, x, seq, E_ING, c, 0); seq += 1
            elif S >= 1:
                blocked += 1
            else:
                oos += 1
    if reacted:
        mode = 0
    st[0] = S; st[1] = A; st[2] = mode
    st[3] += dem; st[4] += served; st[5] += over; st[6] += blocked; st[7] += oos; st[8] += writes; st[9] += ntr; st[10] += sw_cs; st[11] += sw_sc


@njit(cache=True)
def sim_one(Yi, hist, Wi, mui, ali, pp, sc, seed, out):
    C, TT = Yi.shape
    nd = TT - 28
    lo, hi, burst, I, P, qout, DUR, DET = sc[0], sc[1], sc[2] > 0, sc[3], sc[4], sc[5], sc[6], sc[7]
    L = I + P
    maxN = 0
    for t in range(nd):
        n = 0
        for c in range(C):
            n += Yi[c, 28 + t]
        if n > maxN:
            maxN = n
    tm = np.empty(maxN + 1); bb = np.empty(maxN + 1); ho = np.empty(maxN + 1); ch = np.empty(maxN + 1, np.int64)
    cap = (maxN + 2) * (C + 1) + 64
    ht = np.empty(cap); hq = np.empty(cap, np.int64); hk = np.empty(cap, np.int64); hc = np.empty(cap, np.int64); hv = np.empty(cap, np.int64)
    Vv = np.full(C, -1, np.int64); Qk = np.zeros(C, np.int64); Q = np.zeros(C, np.int64); fr = np.empty(C); want = np.zeros(C, np.bool_)
    st = np.zeros(12, np.int64)
    morning = int(pp[12]); tau = pp[13]; maxn = int(pp[14]); keep = int(pp[15])
    wq = np.zeros(C); inc = np.zeros(C, np.int64); cap2 = np.zeros(C, np.int64)
    tab = np.zeros((C, 4097))
    mtr = 0; munits = 0
    np.random.seed(seed)
    ph = np.random.randint(0, 14)
    u0 = 0.1 + 0.9 * np.random.random()
    S = 0; mode = 0; sdays = 0
    for t in range(nd):
        u = lo + (hi - lo) * np.random.random()
        r_out = np.random.random(); f_out = np.random.randint(0, C); a_out = np.random.random() * (1.0 - DUR)
        lvl = hist[t] / 28.0 * 14.0 * u
        if t == 0:
            S = int(math.floor(lvl * u0 + 0.5))
        elif (t + ph) % 14 == 0:
            xs = int(math.floor(lvl + 0.5))
            if xs > S:
                S = xs
        N = 0
        for c in range(C):
            for _ in range(Yi[c, 28 + t]):
                ch[N] = c; N += 1
        for k in range(N):
            tm[k] = np.random.random()
        for k in range(N):
            bb[k] = np.random.random()
        for k in range(N):
            ho[k] = np.random.random()
        if burst:
            for k in range(N):
                if bb[k] < 0.6:
                    tm[k] = 0.83 + ho[k] / 24.0
        order = np.argsort(tm[:N])
        w = Wi[t]
        # ---- quyết định đầu kỳ, áp dụng ngay (mọi việc của kỳ trước đã xong)
        new = decide(mode, S, mui[t], ali[t], w, C, L, pp, Q, fr)
        if new != mode:
            if new == 1:
                st[10] += 1
            else:
                st[11] += 1
        stay = new == 1 and mode == 1 and t > 0
        mode = new
        if mode == 1:
            if morning == 1 and stay:
                # như sản phẩm: giữ phần của hôm trước; hàng nhập thêm chia theo tỉ lệ của lần chia đầu (wq)
                tot = 0
                for c in range(C):
                    Q[c] = Qk[c] if Qk[c] > 0 else 0
                    tot += Q[c]
                if S > tot:
                    alloc_prop(S - tot, wq, C, inc, fr)
                    for c in range(C):
                        Q[c] += inc[c]
                elif S < tot:
                    alloc_prop(S, wq, C, cap2, fr)
                    for c in range(C):
                        if Q[c] > cap2[c]:
                            Q[c] = cap2[c]
            elif morning == 2:
                alloc_opt(S, mui[t], ali[t], w, C, Q, fr, tab)
            else:
                split_quota(S, w, C, Q, fr)
            if morning == 1 and not stay:
                tw = 0.0
                for c in range(C):
                    wq[c] = Q[c]; tw += Q[c]
                if tw <= 0.0:
                    for c in range(C):
                        wq[c] = w[c]
            if tau >= 0.0:
                mv = morning_transfer(Q, mui[t], w, C, tau, maxn, keep, tab)
                if mv > 0:
                    mtr += 1; munits += mv
            sdays += 1
        for c in range(C):
            tg = Q[c] if mode == 1 else S
            Qk[c] = tg
            if Vv[c] != tg:
                st[8] += 1
                Vv[c] = tg
            want[c] = False
        st[0] = S; st[1] = S; st[2] = mode
        day_engine(tm, ch, order, N, st, Vv, Qk, Q, fr, want, ht, hq, hk, hc, hv, w, C, I, P, pp, r_out < qout, f_out, a_out, a_out + DUR, DET, mui[t], ali[t])
        S = st[0]; mode = st[2]
    out[0] = st[3]; out[1] = st[4]; out[2] = st[5]; out[3] = st[6]; out[4] = st[7]; out[5] = sdays; out[6] = st[10]; out[7] = st[11]; out[8] = st[8]; out[9] = st[9]
    out[10] = mtr; out[11] = munits


@njit(parallel=True, cache=True)
def run(Y, hist, W, mu, al, pp, sc, seed):
    """Y (n, C, 28+nd) số bán thật; hist (n, nd) tổng 28 ngày trước; W (n, nd, C) tỉ lệ kênh; mu, al (n, nd) dự báo."""
    n = Y.shape[0]
    out = np.zeros((n, NOUT))
    for i in prange(n):
        sim_one(Y[i], hist[i], W[i], mu[i], al[i], pp, sc, (seed * 7919 + i * 104729 + 12345) % 2147483647, out[i])
    return out
