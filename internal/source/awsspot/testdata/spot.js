callback({
   "vers": 0.01,
   "config": {
      "rate": "perhr",
      "valueColumns": [
         "linux",
         "mswin"
      ],
      "currencies": [
         "USD"
      ],
      "regions": [
         {
            "region": "us-east-1",
            "footnotes": {
               "*": "notAvailableForCCorCGPU"
            },
            "instanceTypes": [
               {
                  "type": "generalCurrentGen",
                  "sizes": [
                     {
                        "size": "m5.large",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.0434"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.1311"
                              }
                           }
                        ]
                     }
                  ]
               },
               {
                  "type": "gpuCurrentGen",
                  "sizes": [
                     {
                        "size": "g4dn.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.2204"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.369"
                              }
                           }
                        ]
                     },
                     {
                        "size": "g4dn.12xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "1.7271"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "3.7326"
                              }
                           }
                        ]
                     },
                     {
                        "size": "g5.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.5006"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.5555"
                              }
                           }
                        ]
                     },
                     {
                        "size": "p2.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.4249"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.5021"
                              }
                           }
                        ]
                     },
                     {
                        "size": "p5.48xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "57.7618"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "N/A*"
                              }
                           }
                        ]
                     },
                     {
                        "size": "p6-b200.48xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "40.5000"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "N/A*"
                              }
                           }
                        ]
                     }
                  ]
               }
            ]
         },
         {
            "region": "us-west-2-lax-1",
            "footnotes": {
               "*": "clusterOnlyInUSEast"
            },
            "instanceTypes": [
               {
                  "type": "generalCurrentGen",
                  "sizes": [
                     {
                        "size": "m5.large",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.014"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.1016"
                              }
                           }
                        ]
                     }
                  ]
               },
               {
                  "type": "gpuCurrentGen",
                  "sizes": [
                     {
                        "size": "g4dn.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.1219"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.2366"
                              }
                           }
                        ]
                     },
                     {
                        "size": "g4dn.12xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.3912"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "2.5992"
                              }
                           }
                        ]
                     }
                  ]
               }
            ]
         },
         {
            "region": "eu-west-2",
            "footnotes": {
               "*": "notAvailableForCCorCGPU"
            },
            "instanceTypes": [
               {
                  "type": "generalCurrentGen",
                  "sizes": [
                     {
                        "size": "m5.large",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.048"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.1221"
                              }
                           }
                        ]
                     }
                  ]
               },
               {
                  "type": "gpuCurrentGen",
                  "sizes": [
                     {
                        "size": "g4dn.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "0.2057"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.351"
                              }
                           }
                        ]
                     },
                     {
                        "size": "g4dn.12xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "1.5834"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "2.6657"
                              }
                           }
                        ]
                     },
                     {
                        "size": "g5.xlarge",
                        "valueColumns": [
                           {
                              "name": "linux",
                              "prices": {
                                 "USD": "N/A*"
                              }
                           },
                           {
                              "name": "mswin",
                              "prices": {
                                 "USD": "0.4887"
                              }
                           }
                        ]
                     }
                  ]
               }
            ]
         }
      ]
   }
});
