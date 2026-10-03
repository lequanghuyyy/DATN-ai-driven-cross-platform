import type { SettingsFixture } from '../features/settings/settings.types';

export const settingsFixture: SettingsFixture = {
  store: {
    name: 'Apex Store Official',
    code: 'APX-STORE-SG01',
    registeredName: 'Nordic Retail Group Pte. Ltd.',
    phone: '+65 6789 0123',
    email: 'admin@apexstore.sg',
    address: '79 Robinson Road, #14-01, Singapore 068897',
    timezone: 'UTC+08:00 · Singapore / Kuala Lumpur',
    currency: 'SGD · Singapore Dollar',
    defaultChannel: 'Shopee Sandbox / Flagship',
    fulfillmentSource: 'Main Warehouse · WH-001',
  },
  warehouse: {
    name: 'Main Central Fulfillment Hub',
    code: 'WH-001',
    location: '20 Tuas South Ave 14, Singapore 637312',
    state: 'Reference node',
    metrics: [
      { id: 'tracked', label: 'Tracked SKUs', value: '342', detail: 'Fixture catalog count' },
      { id: 'on-hand', label: 'On Hand', value: '14,820', detail: 'Supplied fixture total' },
      { id: 'reserved', label: 'Reserved', value: '1,124', detail: 'Supplied fixture total' },
      { id: 'buffer', label: 'Safety Buffer', value: '410', detail: 'Supplied fixture total' },
      { id: 'ats', label: 'Available to Sell', value: '13,286', detail: 'Precomputed in template', emphasis: true },
    ],
  },
  members: [
    { id: 'member-1', initials: 'AA', name: 'Apex Admin', email: 'admin@apexstore.sg', role: 'Admin', status: 'active', lastSession: '12 mins ago · Web fixture' },
    { id: 'member-2', initials: 'MC', name: 'Marcus Chen', email: 'marcus.c@apexstore.sg', role: 'Admin', status: 'active', lastSession: '2 hours ago · Fixture' },
    { id: 'member-3', initials: 'SJ', name: 'Sarah Jenkins', email: 'sarah.j@apexstore.sg', role: 'Staff', status: 'active', lastSession: 'Yesterday 18:40 · POS fixture' },
    { id: 'member-4', initials: 'DL', name: 'David Lee', email: 'david.pos@apexstore.sg', role: 'Staff', status: 'suspended', lastSession: '5 days ago · Fixture' },
  ],
};
