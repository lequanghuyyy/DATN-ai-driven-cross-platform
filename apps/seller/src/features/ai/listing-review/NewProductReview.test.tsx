import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, expect, it, vi } from 'vitest';
import { fixtureGroup } from './listing-review.test-fixtures';
import { wireShop } from './listing-review.wire-fixtures';
import { familySources, NewProductReview } from './NewProductReview';
import { AiProductPairs, productPairs } from './AiProductPairs';
import type { WireDecisionDraft } from './listing-review.types';

afterEach(cleanup);

it('selects a price independently of the reference and resets it when unpaired',async()=>{
  const listings = ['S43','GK1'].map((id,i) => ({
    ...fixtureGroup.listings[0]!, snapshotId:id, sku:id, currency:'VND', price:i?'111111.0':'590000',
    sourceId:wireShop.sources[i]!.id, color:i?null:'Đen', size:i?null:'EU 43',
  }));
  const save=vi.fn(async (_input:WireDecisionDraft)=>{});
  render(<NewProductReview pool={{listings,suggestions:[],candidates:[],options:{}}} ids={['S43']} targets={['GK1']}
    sources={wireShop.sources} disabled={false} save={save} close={()=>{}}/>);
  const pair=()=>fireEvent.click(screen.getByRole('button',{name:/^Ghép GK1/}));
  const price=()=>screen.getByRole('combobox',{name:/Giá trong OctoFlow/});
  const confirm=screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/});
  pair();
  expect(price()).toHaveValue('S43');
  expect(price()).toHaveTextContent('111.111 ₫');
  fireEvent.click(confirm);
  fireEvent.change(price(),{target:{value:'GK1'}});
  expect(confirm).not.toBeChecked();
  fireEvent.click(screen.getByRole('button',{name:/^Bỏ ghép GK1/}));
  expect(screen.getByText(/Giá trong OctoFlow · 590.000 ₫/)).toBeVisible();
  pair();
  expect(price()).toHaveValue('S43');
  fireEvent.change(price(),{target:{value:'GK1'}});
  fireEvent.click(confirm);
  fireEvent.click(screen.getByRole('button',{name:'Lưu nhóm sản phẩm'}));
  await waitFor(()=>expect(save).toHaveBeenCalledOnce());
  expect(save.mock.calls[0]![0].choices[0]).toMatchObject({
    members:['S43','GK1'],price_source_id:'GK1',metadata_source_id:'S43',metadata_override:{sku:'S43'},
  });
});

it('compares three accounts, keeping a name-only observation out of the selected listings', () => {
  const listings = ['A','B','C'].map(id => ({...fixtureGroup.listings[0]!, snapshotId:id,
    sourceId:id, title:'Giày thể thao '+id, sku:id}));
  const grouping = {state:'ready' as const,progress:3,total:3,families:[[['A']],[['B']],[['C']]]};
  const pool = {listings, suggestions:[], candidates:[], options:{A:['B','C'],B:['A','C'],C:['A','B']}};
  const groups = productPairs(pool,grouping);
  expect(groups).toHaveLength(1);
  expect(groups[0]?.targets.map(i=>i.snapshotId)).toEqual(['B','C']);
  expect(productPairs({...pool, options:{A:['B','C'],B:['A'],C:['A']}},grouping)).toHaveLength(2);
  const missingSku=[{...listings[2]!,sku:null}];
  const open=vi.fn();
  render(<AiProductPairs pool={{...pool, listings:listings.slice(0,2), missingSku}} grouping={grouping}
    sources={wireShop.sources} disabled={false} open={open}/>);
  expect(screen.getByText('Giày thể thao C')).toBeVisible();
  expect(screen.getByText(/Thiếu SKU/)).toBeVisible();
  fireEvent.click(screen.getByText('Kiểm tra và ghép'));
  expect(open).toHaveBeenCalledWith(['A'],['B']);
});

it('shows one comparison at a time and preserves the position across keyboard tab switches', () => {
  const listings = ['A','B','C','D'].map((id,i)=>({
    ...fixtureGroup.listings[0]!, snapshotId:id, title:'Sản phẩm '+id, sourceId:wireShop.sources[i%2]!.id,
  }));
  function Results() {
    const [tab,changeTab]=useState<'ai'|'catalog'>();
    return <AiProductPairs pool={{listings,suggestions:[],candidates:[]}}
      grouping={{state:'ready',progress:2,total:2,families:[[['A','B']],[['C','D']]]}}
      tab={tab} changeTab={changeTab} sources={wireShop.sources} disabled={false} open={()=>{}}>
      <input aria-label="Tìm sản phẩm"/>
    </AiProductPairs>;
  }
  render(<Results/>);
  expect(screen.queryByRole('textbox')).toBeNull();
  expect(screen.getByText('Sản phẩm A')).toBeVisible();
  expect(screen.queryByText('Sản phẩm C')).toBeNull();
  fireEvent.click(screen.getByText('Tiếp'));
  expect(screen.getByText('Sản phẩm C')).toBeVisible();
  fireEvent.keyDown(screen.getByRole('tab',{name:/Gợi ý AI/}),{key:'ArrowRight'});
  expect(screen.getByRole('tab',{name:'Tất cả sản phẩm'})).toHaveFocus();
  expect(screen.getByRole('textbox')).toBeVisible();
  expect(screen.queryByRole('article')).toBeNull();
  fireEvent.click(screen.getByRole('tab',{name:/Gợi ý AI/}));
  expect(screen.getByText('Sản phẩm C')).toBeVisible();
  expect(screen.getByText('Tiếp')).toBeDisabled();
});

it('shows a reciprocal product suggestion without search and leaves the ambiguous size unassigned', () => {
  const listings = ['S42','S43','GK1'].map(id => ({
    ...fixtureGroup.listings[0]!, snapshotId:id, sku:id,
    sourceId:wireShop.sources[id==='GK1'?1:0]!.id,
    title:id==='GK1'?'Giày thể thao thoáng mát':'Giày thể thao đa năng',
    size:id==='GK1'?null:'EU '+id.slice(1), color:id==='GK1'?null:'Đen',
  }));
  const pool = {listings, options:{S42:['GK1'],S43:['GK1'],GK1:['S42','S43']}, suggestions:[], candidates:[]};
  const grouping = {state:'ready' as const,progress:2,total:2,families:[[['GK1']],[['S42'],['S43']]]};
  expect(productPairs(pool,{...grouping,state:'partial'})).toHaveLength(0);
  expect(productPairs({...pool,listings:listings.slice(0,2)},grouping)).toHaveLength(0);
  const open=vi.fn();
  const view=render(<AiProductPairs pool={pool} grouping={grouping} sources={wireShop.sources} disabled={false} open={open}/>);
  expect(screen.getByText('Giày thể thao thoáng mát')).toBeInTheDocument();
  fireEvent.click(screen.getByText('Ẩn gợi ý'));
  expect(screen.queryByText('Giày thể thao thoáng mát')).not.toBeInTheDocument();
  fireEvent.click(screen.getByText(/Hiện lại/));
  fireEvent.click(screen.getByText('Kiểm tra và ghép'));
  expect(open).toHaveBeenCalledWith(['S42','S43'],['GK1']);
  view.unmount();
  render(<NewProductReview pool={pool} sources={wireShop.sources} ids={['S42','S43']} targets={['GK1']} disabled={false} close={()=>{}} save={vi.fn()}/>);
  const buttons = screen.getAllByRole('button',{name:/^Ghép GK1/});
  expect(buttons).toHaveLength(2);
  for(const button of buttons) expect(button).toHaveAttribute('aria-pressed','false');
  fireEvent.click(buttons[1]!);
  expect(buttons[0]).toBeDisabled();
  expect(screen.queryByLabelText(/Cỡ và hệ cỡ · GK1/)).toBeNull();
  expect(screen.getByText(/Dùng Đen \/ EU 43/)).toBeVisible();
  expect(screen.getByRole('button',{name:'Lưu nhóm sản phẩm'})).toBeDisabled();
});

it('uses the richest account even when the first reciprocal pair has no sizes, and only fills chosen rows',async()=>{
  const sources = [...wireShop.sources,{...wireShop.sources[0]!,id:'woo',name:'WooCommerce'}];
  const listings = ['GK1','WC-GTT-1','S43','S42'].map((id,i) => ({
    ...fixtureGroup.listings[0]!, snapshotId:id, sku:id,
    sourceId:sources[i===0?1:i===1?2:0]!.id,
    title:i<2?'Giày thể thao '+id:'Giày thể thao đa năng',
    size:i<2?null:'EU '+id.slice(1), color:i<2?null:'Đen',
  }));
  const pool = {listings, suggestions:[], candidates:[], options:{
    GK1:['WC-GTT-1','S42'],'WC-GTT-1':['GK1','S42'],S42:['GK1','WC-GTT-1'],S43:[],
  }};
  const grouping={state:'ready' as const,progress:4,total:4,
    families:[[['GK1']],[['WC-GTT-1']],[['S43'],['S42']]]};
  for(const families of [grouping.families,[...grouping.families].reverse()]){
    const pairs=productPairs(pool,{...grouping,families});
    expect(pairs).toHaveLength(1);
    expect(pairs[0]!.anchors.map(i=>i.snapshotId)).toEqual(['S42','S43']);
  }
  const save=vi.fn(async(_input:WireDecisionDraft)=>{});
  render(<NewProductReview pool={pool} ids={['GK1']} targets={['WC-GTT-1','S43','S42']}
    sources={sources} disabled={false} close={()=>{}} save={save}/>);
  expect(screen.getByLabelText('Tên sản phẩm trong OctoFlow')).toHaveValue('Giày thể thao đa năng');
  expect(screen.getByText(/2 biến thể · 2 bản đăng/)).toBeVisible();
  const confirm=screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/});
  const submit=screen.getByRole('button',{name:'Lưu nhóm sản phẩm'});
  const button=(name:RegExp)=>screen.getByRole('button',{name});
  fireEvent.click(button(/^Ghép GK1 .*EU 43/));
  fireEvent.click(confirm);
  expect(submit).toBeEnabled();
  fireEvent.click(button(/^Bỏ ghép GK1 .*EU 43/));
  expect(submit).toBeDisabled();
  fireEvent.click(button(/^Ghép GK1 .*EU 42/));
  fireEvent.click(button(/^Ghép WC-GTT-1 .*EU 43/));
  expect(screen.getByText(/2 biến thể · 4 bản đăng/)).toBeVisible();
  expect(screen.queryByLabelText(/Cỡ và hệ cỡ/)).toBeNull();
  fireEvent.click(confirm);
  fireEvent.click(submit);
  await waitFor(()=>expect(save).toHaveBeenCalledOnce());
  const {choices}=save.mock.calls[0]![0];
  expect(choices).toMatchObject(['GK1','WC-GTT-1'].map((id,i)=>({
    members:['S'+(42+i),id], metadata_source_id:'S'+(42+i),
    metadata_override:{name:'Giày thể thao đa năng',sku:'S'+(42+i)},
    verifications:[{snapshot_id:id,name:'color',raw:'Đen'},
      {snapshot_id:id,name:'size',raw:'EU '+(42+i),size_state:'verified'}],
  })));
});

it('prioritizes a complete variant over multiple bare SKUs without assigning any of them',()=>{
  const listings=['A','B','C'].map((id,i)=>({...fixtureGroup.listings[0]!,snapshotId:id,
    sourceId:i===2?'full':'bare',sku:id,color:i===2?'Đen':null,size:i===2?'EU 42':null}));
  const [pair]=productPairs({listings,candidates:[],suggestions:[],options:{A:['C'],B:['C'],C:['A']}},
    {state:'ready',progress:3,total:3,families:[[['A'],['B']],[['C']]]});
  expect(pair?.anchors.map(item=>item.snapshotId)).toEqual(['C']);
  expect(pair?.targets.map(item=>item.snapshotId)).toEqual(['A','B']);
});

it('leaves unchecked listings out and never replaces a colour supplied by the other account', async () => {
  const listings = ['S42','S43','L'].map((id,i) => ({
    ...fixtureGroup.listings[0]!, snapshotId:id, sku:id,
    sourceId:wireShop.sources[i===2?1:0]!.id,
    color:i===2?'Black':'Đen',size:i===2?null:'EU '+id.slice(1),
  }));
  const save=vi.fn(async(_input:WireDecisionDraft)=>{});
  render(<NewProductReview pool={{listings,candidates:[],suggestions:[],options:{}}}
    sources={wireShop.sources} ids={['S42','S43']} targets={['L']}
    disabled={false} save={save} close={()=>{}}/>);
  fireEvent.click(screen.getByRole('button',{name:/^Ghép L .*EU 42/}));
  fireEvent.click(screen.getByRole('checkbox',{name:/EU 42/}));
  fireEvent.click(screen.getByRole('button',{name:/^Ghép L .*EU 43/}));
  fireEvent.click(screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/}));
  fireEvent.click(screen.getByRole('button',{name:'Lưu nhóm sản phẩm'}));
  await waitFor(()=>expect(save).toHaveBeenCalledOnce());
  const {choices}=save.mock.calls[0]![0];
  expect(choices).toHaveLength(1);
  expect(choices[0]?.members).toEqual(['S43','L']);
  expect(choices[0]?.verifications).toEqual([
    {snapshot_id:'L',name:'size',raw:'EU 43',size_state:'verified',system:''},
  ]);
});

it('can save the reference alone without assuming missing sizes or importing suggestions',async()=>{
  const listings=['S42','L'].map((id,i)=>({...fixtureGroup.listings[0]!,snapshotId:id,
    sourceId:wireShop.sources[i]!.id,sku:id,size:i?null:'EU 42',color:i?null:'Đen'}));
  const save=vi.fn(async(_input:WireDecisionDraft)=>{});
  render(<NewProductReview pool={{listings,candidates:[],suggestions:[],options:{}}}
    sources={wireShop.sources} ids={['S42']} targets={['L']}
    disabled={false} save={save} close={()=>{}}/>);
  fireEvent.click(screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/}));
  fireEvent.click(screen.getByRole('button',{name:'Lưu nhóm sản phẩm'}));
  await waitFor(()=>expect(save).toHaveBeenCalledOnce());
  expect(save.mock.calls[0]![0].choices).toMatchObject([{members:['S42'],verifications:[]}]);
});

it('keeps two shoe sizes distinct and stages one new parent without an existing SKU lookup', async () => {
  const listings = ['A42','A43','B42','B43','C42'].map(id=>({
    ...fixtureGroup.listings[0]!, title:'Giày thể thao đa năng', snapshotId:id,
    productId:id[0]!, sourceId:wireShop.sources[id.startsWith('A')?0:1]!.id,
    sku:id==='C42'?'B42':id, size:'EU '+id.slice(1), color:'Đen',
  }));
  const pool = {listings, suggestions:[['A42','B42'],['A43','B43']], candidates:[]};
  const ids = familySources(pool,listings[0]!).map(row=>row.snapshotId);
  expect(ids).toEqual(['A42','A43']);
  const save = vi.fn(async (_input:WireDecisionDraft)=>{});
  render(<NewProductReview pool={pool} ids={ids} sources={wireShop.sources} disabled={false} save={save} close={()=>{}}/>);
  expect(screen.getByText(/1 sản phẩm · 2 biến thể · 4 bản đăng/)).toBeInTheDocument();
  const submit=screen.getByRole('button',{name:'Lưu nhóm sản phẩm'});
  expect(submit).toBeDisabled();
  const confirm=screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/});
  fireEvent.click(confirm);
  fireEvent.change(screen.getAllByRole('combobox')[0]!,{target:{value:''}});
  expect(submit).toBeDisabled();
  fireEvent.change(screen.getAllByRole('combobox')[0]!,{target:{value:'B42'}});
  fireEvent.click(confirm);
  fireEvent.click(submit);
  await waitFor(()=>expect(save).toHaveBeenCalledOnce());
  const value=save.mock.calls[0]![0];
  expect(value.action).toBe('create');
  expect(value.choices.map(c=>c.members)).toEqual(pool.suggestions);
  expect(value.choices[0]!.new_family_key).toBeTruthy();
  expect(value.choices[0]!.new_family_key).toBe(value.choices[1]!.new_family_key);
  expect(value.choices.every(c=>c.target===null && c.unit_listing_confirmed)).toBe(true);
});

it('keeps a size found only on the second account and requires missing evidence before save',async()=>{
 const listings=['A42','B42','B43'].map(id=>({...fixtureGroup.listings[0]!,snapshotId:id,sourceId:wireShop.sources[id.startsWith('A')?0:1]!.id,sku:id,color:'Đen',size:id==='B43'?null:'EU 42'}));
 const save=vi.fn(async(_input:WireDecisionDraft)=>{});
 render(<NewProductReview pool={{listings,suggestions:[['A42','B42']],candidates:[],options:{}}} ids={['A42','B43']} sources={wireShop.sources} disabled={false} close={()=>{}} save={save}/>);
 const confirm=screen.getByRole('checkbox',{name:/Tôi đã kiểm tra/});
 expect(confirm).toBeDisabled();
 fireEvent.change(screen.getByLabelText(/Cỡ và hệ cỡ · B43/),{target:{value:'EU 43'}});
 fireEvent.click(confirm);
 fireEvent.click(screen.getByRole('button',{name:'Lưu nhóm sản phẩm'}));
 await waitFor(()=>expect(save).toHaveBeenCalledOnce());
 expect(save.mock.calls[0]![0].choices[1]?.verifications[0]).toMatchObject({snapshot_id:'B43',raw:'EU 43',name:'size'});
});
